package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/khushmeeet/docket/internal/api"
	"github.com/khushmeeet/docket/internal/server"
	"github.com/khushmeeet/docket/internal/store"
)

// tester runs dk commands against a real server on an empty database.
type tester struct {
	*testing.T
	env map[string]string
}

func newTester(t *testing.T) *tester {
	t.Helper()
	dbURL := os.Getenv("DOCKET_TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("DOCKET_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
		t.Fatal(err)
	}
	conn.Close(ctx)
	st, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	srv, err := server.New(st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return &tester{t, map[string]string{"DOCKET_URL": ts.URL}}
}

func (t *tester) run(stdin string, args ...string) (code int, stdout, stderr string) {
	var out, errs bytes.Buffer
	code = Run(context.Background(), args, Env{Stdin: strings.NewReader(stdin), Stdout: &out, Stderr: &errs,
		Getenv: func(k string) string { return t.env[k] }})
	return code, out.String(), errs.String()
}

// ok runs a command that must work, and gives its output.
func (t *tester) ok(args ...string) string {
	t.Helper()
	code, out, errs := t.run("", args...)
	if code != 0 {
		t.Fatalf("dk %s: exit %d: %s", strings.Join(args, " "), code, errs)
	}
	return out
}

func (t *tester) fails(want int, msg string, args ...string) {
	t.Helper()
	code, out, errs := t.run("", args...)
	if code != want || !strings.Contains(errs, msg) || out != "" {
		t.Errorf("dk %s: exit %d, stdout %q, stderr %q; want exit %d with %q", strings.Join(args, " "), code, out, errs, want, msg)
	}
}

func (t *tester) contains(out string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(out, p) {
			t.Errorf("%q is not in:\n%s", p, out)
		}
	}
}

func (t *tester) task(id string) api.TaskDetail {
	t.Helper()
	var d api.TaskDetail
	if err := json.Unmarshal([]byte(t.ok("show", id, "--json")), &d); err != nil {
		t.Fatal(err)
	}
	return d
}

// replaceOn turns on, for one test, what replaces text.
func replaceOn(t *testing.T) {
	old := replaceText
	replaceText = true
	t.Cleanup(func() { replaceText = old })
}

func TestReplaceIsOff(tt *testing.T) {
	t := newTester(tt)
	t.ok("project", "add", "Nightlight", "--key", "NL")
	t.env["DOCKET_PROJECT"] = "NL"
	t.ok("add", "Old", "--body", "Old text")
	t.ok("notes", "append", "Old notes")
	for _, args := range [][]string{
		{"edit", "NL-1", "--title", "New"},
		{"edit", "NL-1", "--body", "New"},
		{"edit", "NL-1", "--body-file", "-"},
		{"edit", "NL-1", "--body", "", "--status", "done"},
		{"notes", "save", "--version", "1"},
		{"help", "notes", "save"},
	} {
		t.fails(2, "off for now", args...)
	}
	if d := t.task("NL-1"); d.Title != "Old" || d.Body != "Old text" || d.Status != "inbox" {
		t.Errorf("got %+v", d)
	}
	if out := t.ok("notes"); out != "Old notes\n" {
		t.Errorf("notes: %q", out)
	}
	help := t.ok("help") + t.ok("help", "edit") + t.ok("help", "notes")
	for _, s := range []string{"notes save", "--title", "--body TEXT", "--body-file FILE"} {
		if strings.Contains(help, s) {
			t.Errorf("the help shows %q, which is off:\n%s", s, help)
		}
	}

	// The other parts of a task can change.
	t.ok("edit", "NL-1", "--append", "More", "--status", "doing", "--type", "bug", "--step", "one")
	if d := t.task("NL-1"); d.Body != "Old text\n\nMore" || d.Status != "doing" || d.Type != "bugfix" || len(d.Checklist) != 1 {
		t.Errorf("got %+v", d)
	}
}

func TestTasks(tt *testing.T) {
	replaceOn(tt)
	t := newTester(tt)
	t.ok("project", "add", "Nightlight", "--key", "nl", "--color", "Teal")
	t.ok("project", "add", "Hearth", "--key", "HR")

	// Flags can come after the title, and long text from stdin.
	code, out, errs := t.run("Line 1\n\n- a\n", "add", "Fix tailing", "-p", "nl", "--type", "bug", "--step", "one", "--step", "two", "--body-file", "-")
	if code != 0 || !strings.HasPrefix(out, "NL-1  inbox  bugfix  Fix tailing  [0/2 steps]") {
		t.Fatalf("exit %d: %q %q", code, out, errs)
	}
	t.contains(t.ok("show", "nl-1"), "NL-1  Fix tailing", "status: inbox  type: bugfix  flagged: false", "/p/NL/1\n", "\nLine 1\n\n- a\n", "1. [ ] one\n2. [ ] two\n")

	t.contains(t.ok("step", "check", "NL-1", "2"), "Checklist (1/2)", "2. [x] two")
	t.ok("step", "uncheck", "NL-1", "2")
	t.ok("step", "edit", "NL-1", "2", "second")
	t.contains(t.ok("step", "remove", "NL-1", "1", "1"), "Checklist (0/1)\n1. [ ] second\n")
	t.ok("edit", "NL-1", "--append", "Found it.", "--title", "Fix log tailing")
	if d := t.task("NL-1"); d.Title != "Fix log tailing" || d.Body != "Line 1\n\n- a\n\nFound it." || d.Type != "bugfix" {
		t.Errorf("got %+v", d)
	}

	t.env["DOCKET_PROJECT"] = "HR"
	t.ok("add", "--", "-v prints twice")
	t.contains(t.ok("status", "NL-1", "HR-1", "doing"), "NL-1  doing", "HR-1  doing")
	if out := t.ok("list"); strings.Contains(out, "NL-1") || !strings.Contains(out, "-v prints twice") {
		t.Errorf("list with DOCKET_PROJECT:\n%s", out)
	}
	t.contains(t.ok("list", "-A", "--type", "bug"), "NL-1")
	t.contains(t.ok("search", "log", "tail", "-p", "NL"), "NL-1")
	t.ok("flag", "HR-1")
	t.contains(t.ok("now"), "Doing (2)", "[flagged]", "Flagged (0)")
	t.ok("unflag", "HR-1")
	t.contains(t.ok("move", "nl-1", "HR"), "NL-1 is now HR-2.")
	t.fails(3, "has a new ID", "show", "NL-1")

	t.ok("archive", "HR-2")
	t.contains(t.ok("archived"), "Projects (0)", "Tasks (1)\nHR-2")
	t.contains(t.ok("search", "tailing"), "No tasks.", "1 archived")
	t.contains(t.ok("search", "tailing", "--archived"), "HR-2")
	t.ok("restore", "HR-2")
	t.ok("project", "archive", "HR")
	t.fails(4, "is archived", "add", "x")
	t.ok("project", "restore", "HR")
	t.contains(t.ok("project", "edit", "HR", "--name", "Hearth 2"), "HR  2 open  0 done  Hearth 2")
	t.contains(t.ok("project", "show", "HR"), "Hearth 2", "HR-2")
	t.contains(t.ok("export"), `"id": "HR-2"`)

	// The tasks before the one that fails are changed, and the output says so.
	code, out, errs = t.run("", "status", "HR-1", "HR-99", "done")
	if code != 3 || !strings.Contains(out, "HR-1  done") || !strings.Contains(errs, "HR-99") {
		t.Errorf("exit %d: %q %q", code, out, errs)
	}
}

func TestInboxAndProjects(tt *testing.T) {
	t := newTester(tt)
	t.contains(t.ok("projects"), "No projects.", "dk project add")
	t.ok("project", "add", "Nightlight", "--key", "NL")
	t.ok("project", "add", "Hearth", "--key", "HR")
	if out := t.ok("inbox"); out != "No tasks.\n" {
		t.Errorf("empty inbox: %q", out)
	}
	t.ok("add", "Fix tailing", "-p", "NL")
	t.ok("add", "Dark mode", "-p", "HR")
	t.ok("add", "Sorted", "-p", "NL", "--status", "todo")
	t.ok("add", "Complete", "-p", "HR", "--status", "done")

	// Inbox has the tasks of all projects, also when DOCKET_PROJECT names one.
	t.env["DOCKET_PROJECT"] = "NL"
	out := t.ok("inbox")
	t.contains(out, "NL-1  inbox  feature  Fix tailing\n", "HR-1  inbox  feature  Dark mode\n")
	if strings.Count(out, "\n") != 2 {
		t.Errorf("inbox:\n%s", out)
	}
	t.contains(t.ok("projects"), "NL  2 open  0 done  Nightlight\n", "HR  1 open  1 done  Hearth\n")

	t.ok("project", "archive", "HR")
	if out := t.ok("inbox"); out != "NL-1  inbox  feature  Fix tailing\n" {
		t.Errorf("inbox with an archived project: %q", out)
	}
	if out := t.ok("projects"); out != "NL  2 open  0 done  Nightlight\n" {
		t.Errorf("projects with an archived project: %q", out)
	}
	t.fails(2, "unexpected argument", "inbox", "NL")
	t.fails(2, "unexpected argument", "projects", "NL")
}

func TestStepAdd(tt *testing.T) {
	t := newTester(tt)
	t.ok("project", "add", "Nightlight", "--key", "NL")
	t.ok("add", "Fix tailing", "-p", "NL", "--step", "one")
	t.ok("step", "check", "NL-1", "1")

	// New steps go at the end, not done, and the other steps stay.
	t.contains(t.ok("step", "add", "nl-1", "two words", "three"), "Checklist (1/3)\n1. [x] one\n2. [ ] two words\n3. [ ] three\n")
	if d := t.task("NL-1"); len(d.Checklist) != 3 || d.StepsDone != 1 || d.Checklist[2].Text != "three" {
		t.Errorf("got %+v", d)
	}
	t.fails(2, "an argument is missing", "step", "add", "NL-1")
	t.fails(3, "NL-9", "step", "add", "NL-9", "x")
}

func TestFilters(tt *testing.T) {
	t := newTester(tt)
	t.ok("project", "add", "Nightlight", "--key", "NL")
	t.ok("project", "add", "Hearth", "--key", "HR")
	t.ok("add", "Fix tailing", "-p", "NL", "--type", "bug", "--status", "done")
	t.ok("add", "Fix colors", "-p", "NL", "--status", "todo", "--body", "The watcher drops events.")
	t.ok("add", "Fix sound", "-p", "HR", "--status", "todo")

	// only runs a command that must work, and checks the IDs at the start of its lines.
	only := func(want string, args ...string) {
		t.Helper()
		code, out, errs := t.run("", args...)
		got := strings.Join(regexp.MustCompile(`(?m)^[A-Z]+-\d+`).FindAllString(out, -1), " ")
		if code != 0 || got != want || errs != "" {
			t.Errorf("dk %s: exit %d, got %q, want %q; stderr %q", strings.Join(args, " "), code, got, want, errs)
		}
	}
	only("NL-2", "list", "-p", "NL")
	only("NL-1", "list", "--status", "done")
	only("NL-1", "list", "--status", "all", "--type", "bug")
	only("NL-1", "search", "fix", "--status", "done")
	only("HR-1", "search", "fix", "-p", "HR")
	t.env["DOCKET_PROJECT"] = "HR"
	only("HR-1", "search", "fix")
	only("NL-2", "search", "fix", "colors", "-A")
	t.env["DOCKET_PROJECT"] = ""

	// The limits, and the lines that say that there is more.
	only("NL-2", "list", "-p", "NL", "--limit", "1") // not cut, so stderr says nothing
	t.contains(t.ok("search", "fix", "--limit", "1"), "These are the first 1 of 3 matches.")
	if out := t.ok("search", "fix", "--limit", "200"); strings.Count(out, "\n") != 3 {
		t.Errorf("search with all the matches:\n%s", out)
	}
	t.fails(2, "from 1 to 200", "search", "fix", "--limit", "0")
	t.fails(2, "from 1 to 200", "search", "fix", "--limit", "201")
	if out := t.ok("search", "watcher"); out != "NL-2  todo  feature  Fix colors\n    watcher drops events\n" {
		t.Errorf("search in a description: %q", out)
	}
}

func TestOneChange(tt *testing.T) {
	replaceOn(tt)
	t := newTester(tt)
	t.ok("project", "add", "Nightlight", "--key", "NX", "--color", "teal")
	t.fails(2, "say what to change", "project", "edit", "NX")
	t.contains(t.ok("project", "edit", "NX", "--key", "NL"), "NL  0 open  0 done  Nightlight")
	var p api.Project
	if err := json.Unmarshal([]byte(t.ok("project", "edit", "NL", "--color", "Coral", "--json")), &p); err != nil || p.Color != colors["coral"] || p.Name != "Nightlight" {
		t.Errorf("got %+v, %v", p, err)
	}
	if out := t.ok("project", "show", "NL"); out != "NL  0 open  0 done  Nightlight\n" {
		t.Errorf("a project with no tasks: %q", out)
	}

	t.ok("add", "One", "-p", "NL")
	t.ok("add", "Two", "-p", "NL")
	t.ok("edit", "NL-1", "--type", "bug")
	t.ok("edit", "NL-1", "--body", "Text")
	if d := t.task("NL-1"); d.Type != "bugfix" || d.Body != "Text" || d.Title != "One" {
		t.Errorf("got %+v", d)
	}
	t.contains(t.ok("step", "add", "NL-1", "--", "--one", "--two"), "1. [ ] --one\n2. [ ] --two\n")

	// One task is a JSON object, more than one is an array.
	var many []api.TaskDetail
	if err := json.Unmarshal([]byte(t.ok("status", "NL-1", "NL-2", "doing", "--json")), &many); err != nil || len(many) != 2 {
		t.Errorf("got %+v, %v", many, err)
	}
	if out := t.ok("status", "NL-1", "todo", "--json"); !strings.HasPrefix(out, "{") {
		t.Errorf("one task as JSON: %s", out)
	}
	out := t.ok("show", "NL-2", "NL-1")
	if !strings.HasPrefix(out, "NL-2  Two\n") || strings.Count(out, "\n---\n\nNL-1  One\n") != 1 || strings.Count(out, "Checklist") != 1 {
		t.Errorf("show with two tasks:\n%s", out)
	}
	t.fails(3, "NL-99", "status", "NL-99", "done")

	// An address can be without http://.
	t.contains(t.ok("projects", "--server", strings.TrimPrefix(t.env["DOCKET_URL"], "http://")), "NL  2 open")
}

// Someone else changes the notes each time after dk reads them and before it saves.
func TestAppendWhileTheNotesChange(tt *testing.T) {
	t := newTester(tt)
	t.ok("project", "add", "Nightlight", "--key", "NL")
	t.env["DOCKET_PROJECT"] = "NL"
	to, err := url.Parse(t.env["DOCKET_URL"])
	if err != nil {
		t.Fatal(err)
	}
	other := &tester{tt, map[string]string{"DOCKET_URL": t.env["DOCKET_URL"], "DOCKET_PROJECT": "NL"}}
	proxy := httputil.NewSingleHostReverseProxy(to)
	saves, conflicts := 0, 0
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			if saves++; saves <= conflicts {
				if code, _, errs := other.run("", "notes", "append", "--", "- theirs"); code != 0 {
					t.Errorf("the other change: %s", errs)
				}
			}
		}
		proxy.ServeHTTP(w, r)
	}))
	defer ts.Close()
	t.env["DOCKET_URL"] = ts.URL

	conflicts = 4
	if out := t.ok("notes", "append", "--", "- mine"); out != "Saved the notes of NL.\n" || saves != 5 {
		t.Errorf("%d saves: %q", saves, out)
	}
	want := strings.Repeat("- theirs\n", 4) + "- mine\n"
	if out := t.ok("notes"); out != want {
		t.Errorf("notes: %q, want %q", out, want)
	}

	// It stops after 5 tries, and does not say that it saved the text.
	saves, conflicts = 0, 5
	t.fails(5, "changed", "notes", "append", "--", "- lost")
	if out := t.ok("notes"); saves != 5 || strings.Contains(out, "lost") {
		t.Errorf("%d saves, notes: %q", saves, out)
	}
}

func TestLimitSaysThatTheListIsCut(tt *testing.T) {
	t := newTester(tt)
	t.ok("project", "add", "Nightlight", "--key", "NL")
	t.ok("add", "a", "-p", "NL")
	t.ok("add", "b", "-p", "NL")
	code, out, errs := t.run("", "list", "--limit", "1", "--json")
	var got api.Tasks
	if err := json.Unmarshal([]byte(out), &got); code != 0 || err != nil || len(got.Tasks) != 1 || !strings.Contains(errs, "first 1 of 2") {
		t.Errorf("exit %d: %q %q", code, out, errs)
	}
}

func TestNotes(tt *testing.T) {
	replaceOn(tt)
	t := newTester(tt)
	t.ok("project", "add", "Nightlight", "--key", "NL")
	t.env["DOCKET_PROJECT"] = "NL"
	if code, _, errs := t.run("# Plan\n\n- cache #bug\n", "notes", "append"); code != 0 {
		t.Fatal(errs)
	}
	t.ok("notes", "append", "--", "- dark mode")
	code, out, errs := t.run("", "notes", "-n")
	if code != 0 || out != "   1  # Plan\n   2  \n   3  - cache #bug\n   4  - dark mode\n" {
		t.Errorf("notes: %q", out)
	}
	v := regexp.MustCompile(`^version: (\d+)\n$`).FindStringSubmatch(errs)
	if v == nil {
		t.Fatalf("stderr: %q", errs)
	}
	t.fails(2, "--version", "notes", "task", "3")
	t.contains(t.ok("notes", "task", "3", "4", "--version", v[1]), "NL-1  inbox  bugfix   cache\n", "NL-2  inbox  feature  dark mode\n")
	if out := t.ok("notes", "NL"); out != "# Plan\n\n- cache [NL-1]\n- dark mode [NL-2]\n" {
		t.Errorf("notes: %q", out)
	}

	t.fails(5, "Read them again", "notes", "save", "--version", v[1])
	var n api.Notes
	if err := json.Unmarshal([]byte(t.ok("notes", "--json")), &n); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "notes.md")
	if err := os.WriteFile(file, []byte("New\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.fails(2, "give --version", "notes", "save", "--file", file)
	t.fails(5, "Read them again", "notes", "save", "--version", "0", "--file", file)
	t.fails(5, "Read them again", "notes", "task", "1", "--version", "0")
	version, _ := json.Marshal(n.Version)
	t.ok("notes", "save", "--version", string(version), "--file", file)
	if out := t.ok("notes"); out != "New\n" {
		t.Errorf("notes: %q", out)
	}
}

func TestJoinNotes(t *testing.T) {
	for _, c := range [][3]string{
		{"", "a\n", "a"},
		{"a\n", "b", "a\n\nb"},
		{"a\n- b", "- c", "a\n- b\n- c"},
		{"1. b", "2. c\n", "1. b\n2. c"},
		{"- b", "c", "- b\n\nc"},
	} {
		if got := joinNotes(c[0], c[1]); got != c[2] {
			t.Errorf("joinNotes(%q, %q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

// These need no database.
func TestCommandLine(tt *testing.T) {
	replaceOn(tt)
	t := &tester{tt, map[string]string{}}
	for _, args := range [][]string{nil, {"help"}, {"--help"}} {
		t.contains(t.ok(args...), "Usage: dk COMMAND", "DOCKET_URL")
	}
	t.contains(t.ok("add", "-h"), "Usage: dk add TITLE", "--body-file FILE")
	t.contains(t.ok("help", "search"), "All the words must match.\n")
	for i := range commands {
		t.contains(t.ok(append([]string{"help"}, strings.Fields(commands[i].name)...)...), "Usage: dk "+commands[i].usage())
	}
	t.fails(2, `no command "nope"`, "nope")
	t.fails(2, "step add, step check", "step")
	t.fails(2, "Usage: dk show ID...", "show")
	t.fails(2, "Put text with spaces in quotes", "add", "two", "words", "-p", "NL")
	t.fails(2, "DOCKET_PROJECT", "add", "x")
	t.fails(2, "not both", "edit", "NL-1", "--body", "x", "--body-file", "y")
	t.fails(2, "say what to change", "edit", "NL-1")
	t.fails(2, "dk project archive", "archive", "NL")
	t.fails(2, "not a number", "step", "check", "NL-1", "0")
	t.fails(2, "not a server address", "now", "--server", "ftp://x")
}

// A page where the API should be must not look like "not found" (3).
func TestServerWithoutAPI(tt *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
	}))
	t := &tester{tt, map[string]string{"DOCKET_URL": ts.URL}}
	t.fails(1, "update the server", "show", "NL-1")
	ts.Close()
	t.fails(1, "cannot reach Docket", "now")
}

func TestConfig(tt *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, "{}")
	}))
	defer ts.Close()
	home := tt.TempDir()
	t := &tester{tt, map[string]string{"HOME": home}}
	file := filepath.Join(home, ".config", "docket", "config.json")

	t.contains(t.ok("config"), defaultServer+" (from the default)", file)
	t.fails(2, "an argument is missing", "config", "server")
	t.fails(2, "not a server address", "config", "server", "ftp://x")
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("a refused address made the file: %v", err)
	}

	// The saved address gets its http://, and the next commands use it.
	t.contains(t.ok("config", "server", strings.TrimPrefix(ts.URL, "http://")), "Saved the server "+ts.URL)
	t.contains(t.ok("config"), ts.URL+" (from the config file)")
	t.contains(t.ok("projects"), "No projects.")

	// DOCKET_URL goes before the file, and --server before both.
	t.env["DOCKET_URL"] = "http://env.test"
	t.contains(t.ok("config"), "http://env.test (from DOCKET_URL)")
	t.contains(t.ok("config", "--server", "http://flag.test"), "http://flag.test (from --server)")
	t.contains(t.ok("--server", "http://flag.test", "config", "--json"), `"from": "--server"`)
	if _, _, errs := t.run("", "config", "server", ts.URL); !strings.Contains(errs, "DOCKET_URL is set") {
		t.Errorf("no warning about DOCKET_URL: %q", errs)
	}
	t.env["DOCKET_URL"] = ""

	// With a broken file, dk does not go to the default server.
	if err := os.WriteFile(file, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.fails(1, "cannot use the config file", "projects")
	t.contains(t.ok("help"), "config server ADDRESS")
	t.contains(t.ok("projects", "--server", ts.URL), "No projects.")
	t.ok("config", "server", ts.URL)
	t.contains(t.ok("projects"), "No projects.")

	t.env = map[string]string{"HOME": home, "XDG_CONFIG_HOME": filepath.Join(home, "xdg")}
	t.contains(t.ok("config"), defaultServer, filepath.Join(home, "xdg", "docket", "config.json"))
}
