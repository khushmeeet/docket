package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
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
