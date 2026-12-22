package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/khushmeeet/docket/internal/api"
	"github.com/khushmeeet/docket/internal/store"
)

// testServer runs Docket on an empty database. Set DOCKET_TEST_DATABASE_URL to a
// database that the tests can wipe.
func testServer(t *testing.T) *httptest.Server {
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
	srv, err := New(st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts
}

var client = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func get(t *testing.T, ts *httptest.Server, path string) (int, string) {
	t.Helper()
	res, err := client.Get(ts.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if strings.Contains(string(body), "ZgotmplZ") {
		t.Errorf("GET %s: a template value was refused (ZgotmplZ)", path)
	}
	return res.StatusCode, string(body)
}

// post sends a form as the browser does from Docket's own pages, and gives the status and the redirect.
func post(t *testing.T, ts *httptest.Server, path string, form url.Values) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, ts.URL+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode, res.Header.Get("Location")
}

// editTask saves the edit form of a task as a page that loaded just now does.
func editTask(t *testing.T, ts *httptest.Server, ref string, form url.Values) (int, string) {
	t.Helper()
	form.Set("version", editVersion(t, ts, ref))
	return post(t, ts, "/t/"+ref+"/edit", form)
}

// editVersion reads the version of a task from its edit form.
func editVersion(t *testing.T, ts *httptest.Server, ref string) string {
	t.Helper()
	_, body := get(t, ts, "/p/"+strings.Replace(ref, "-", "/", 1)+"?edit=1")
	m := regexp.MustCompile(`name="version" value="([0-9a-f]{32})"`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no version in the edit form of %s", ref)
	}
	return m[1]
}

func wantRedirect(t *testing.T, status int, loc, want string) {
	t.Helper()
	if status != http.StatusSeeOther || loc != want {
		t.Fatalf("got %d to %q, want 303 to %q", status, loc, want)
	}
}

func wantContains(t *testing.T, body string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(body, p) {
			t.Errorf("page does not contain %q", p)
		}
	}
}

func TestFirstRun(t *testing.T) {
	ts := testServer(t)
	code, body := get(t, ts, "/")
	if code != 200 {
		t.Fatalf("Now: %d", code)
	}
	wantContains(t, body, "Welcome to Docket", "Start with a project", `data-open-palette="project"`,
		`href="/?dialog=new-project" class="btn btn-primary intro-action"`)
	if strings.Contains(body, `class="sidebar"`) {
		t.Error("the intro shows the sidebar")
	}
	_, body = get(t, ts, "/inbox")
	wantContains(t, body, `class="sidebar"`)
	// Without JavaScript the button is a link that opens the New project dialog on the intro.
	_, body = get(t, ts, "/?dialog=new-project")
	wantContains(t, body, "Welcome to Docket", `<dialog id="new-project" class="dialog" aria-labelledby="np-head" open>`)
	_, body = get(t, ts, "/?dialog=new-task")
	wantContains(t, body, "Make a project first")
}

func TestProjectsAndTasks(t *testing.T) {
	ts := testServer(t)

	code, loc := post(t, ts, "/projects", url.Values{"name": {"Nightlight"}, "key": {"nl"}, "color": {"#E9B83A"}, "back": {"/"}})
	wantRedirect(t, code, loc, "/p/NL/notes")

	// A key in use reopens the dialog with the reason and the typed values.
	code, loc = post(t, ts, "/projects", url.Values{"name": {"Night"}, "key": {"NL"}, "color": {"#E9B83A"}, "back": {"/inbox"}})
	if code != http.StatusSeeOther || !strings.HasPrefix(loc, "/inbox?") || !strings.Contains(loc, "dialog=new-project") {
		t.Fatalf("got %d to %q", code, loc)
	}
	_, body := get(t, ts, loc)
	wantContains(t, body, "NL is in use by Nightlight.", `value="Night"`, `<dialog id="new-project" class="dialog" aria-labelledby="np-head" open>`)

	// From the command palette, a project has no color: it gets the next free one, Coral
	// after Nightlight's Amber. A refused project answers 422 with the reason, for the palette.
	code, loc = post(t, ts, "/projects", url.Values{"name": {"Home lab"}, "key": {"HL"}, "palette": {"1"}, "back": {"/"}})
	wantRedirect(t, code, loc, "/p/HL/notes")
	_, body = get(t, ts, "/p/HL")
	wantContains(t, body, `<span class="dot" style="background: #F0896A" aria-hidden="true"></span>Home lab`)
	if code, _ := post(t, ts, "/projects", url.Values{"name": {"Home"}, "key": {"HL"}, "palette": {"1"}, "back": {"/"}}); code != http.StatusUnprocessableEntity {
		t.Errorf("palette project with a key in use: %d, want 422", code)
	}
	post(t, ts, "/p/HL/archive", url.Values{"back": {"/"}})

	code, loc = post(t, ts, "/tasks", url.Values{"project": {"NL"}, "title": {"Shareable link"}, "type": {"bugfix"}, "back": {"/p/NL"}})
	if code != http.StatusSeeOther || !strings.HasPrefix(loc, "/p/NL?") || !strings.Contains(loc, "made=NL-1") {
		t.Fatalf("new task: %d to %q", code, loc)
	}
	// The page names the new task, but only when this server put the ID in the URL.
	_, body = get(t, ts, loc)
	wantContains(t, body, `Made <a href="/p/NL/1">NL-1</a>. It is in Inbox.`)
	_, body = get(t, ts, "/p/NL?made=NL-1&sig=forged")
	if strings.Contains(body, "Made <a") {
		t.Error("a made note showed without this server's signature")
	}
	code, loc = post(t, ts, "/tasks", url.Values{"project": {"NL"}, "title": {"  "}, "back": {"/p/NL"}})
	if code != http.StatusSeeOther || !strings.Contains(loc, "dialog=new-task") {
		t.Fatalf("empty title: %d to %q", code, loc)
	}

	_, body = get(t, ts, "/p/NL")
	wantContains(t, body, "NL-1", "Shareable link", "label-important", "Bug fix", "1 open · 0 done", `<h2 class="leader">Inbox <small>1</small></h2>`)
	_, body = get(t, ts, "/inbox")
	wantContains(t, body, "NL-1", `Inbox<span class="count">1</span>`)

	code, loc = post(t, ts, "/t/NL-1/status", url.Values{"status": {"doing"}, "back": {"/p/NL/1"}})
	wantRedirect(t, code, loc, "/p/NL/1")
	code, loc = post(t, ts, "/t/NL-1/flag", url.Values{"flagged": {"true"}, "back": {"/"}})
	wantRedirect(t, code, loc, "/")
	_, body = get(t, ts, "/")
	// A task in Doing shows only there, with its flag. After the first project, Now has the sidebar and no intro.
	wantContains(t, body, `<h2 class="leader">Doing <small>1</small></h2>`, `data-task="NL-1" data-flagged="true"`, "Nightlight", `class="sidebar"`)
	if strings.Contains(body, "Welcome to Docket") {
		t.Error("Now shows the intro after a project exists")
	}
	post(t, ts, "/t/NL-1/flag", url.Values{"flagged": {"false"}, "back": {"/"}})
	_, body = get(t, ts, "/")
	wantContains(t, body, `data-task="NL-1" data-flagged="false"`)
	post(t, ts, "/t/NL-1/flag", url.Values{"flagged": {"true"}, "back": {"/"}})
	// The status menu numbers its options from 1, for the keys 1 to 4.
	wantContains(t, body, `<kbd class="kbd">1</kbd></button>`, `<kbd class="kbd">4</kbd></button>`)

	code, _ = editTask(t, ts, "NL-1", url.Values{
		"title": {"Shareable no-signup link"}, "body": {"Guests **join** from a link. <script>alert(1)</script>"},
		"step_id": {"0", "0"}, "step_text": {"Session token", "Join page"}, "back": {"/p/NL/1"},
	})
	if code != http.StatusSeeOther {
		t.Fatalf("edit: %d", code)
	}
	_, body = get(t, ts, "/p/NL/1")
	wantContains(t, body, "Shareable no-signup link", "<strong>join</strong>", "Session token", "0 of 2", `data-panel data-task="NL-1"`)
	if strings.Contains(body, "<script>alert(1)</script>") {
		t.Error("raw HTML in a description reached the page")
	}
	code, _ = editTask(t, ts, "NL-1", url.Values{"title": {""}, "back": {"/p/NL/1"}})
	if code != http.StatusUnprocessableEntity {
		t.Errorf("edit with no title: %d, want 422", code)
	}
	_, body = get(t, ts, "/p/NL/1?edit=1")
	wantContains(t, body, `data-edit`, `name="step_text"`, `value="Session token"`)

	code, loc = post(t, ts, "/t/NL-1/archive", url.Values{"back": {"/p/NL"}})
	wantRedirect(t, code, loc, "/p/NL")
	_, body = get(t, ts, "/archive")
	wantContains(t, body, "NL-1", "Restore")
	code, loc = post(t, ts, "/t/NL-1/restore", url.Values{"back": {"/archive"}})
	wantRedirect(t, code, loc, "/archive")
	code, loc = post(t, ts, "/p/HL/restore", url.Values{"back": {"/archive"}})
	wantRedirect(t, code, loc, "/archive")
	_, body = get(t, ts, "/archive")
	wantContains(t, body, "Nothing is archived.")
}

func TestEditAndArchiveProject(t *testing.T) {
	ts := testServer(t)
	post(t, ts, "/projects", url.Values{"name": {"Docket"}, "key": {"DK"}, "color": {"#4FB8B0"}})
	_, body := get(t, ts, "/p/DK")
	wantContains(t, body, `id="edit-project"`, `id="ep-key"`)

	code, loc := post(t, ts, "/p/DK/edit", url.Values{"name": {"Docket app"}, "key": {"DKA"}, "color": {"#5F9FF0"}, "back": {"/p/DK"}})
	wantRedirect(t, code, loc, "/p/DKA")
	// A key in small letters goes to the key in capitals, with the query.
	res, err := client.Get(ts.URL + "/p/dka/board?done=1")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusMovedPermanently || res.Header.Get("Location") != "/p/DKA/board?done=1" {
		t.Errorf("small-letter key: %d to %q", res.StatusCode, res.Header.Get("Location"))
	}
	post(t, ts, "/tasks", url.Values{"project": {"DKA"}, "title": {"First"}})
	// The list shows only the statuses that have tasks.
	_, body = get(t, ts, "/p/DKA")
	wantContains(t, body, `<h2 class="leader">Inbox <small>1</small></h2>`)
	if strings.Contains(body, `<h2 class="leader">Doing`) {
		t.Error("the list shows an empty status group")
	}
	_, body = get(t, ts, "/p/DKA")
	wantContains(t, body, "Locked, because Docket app has tasks.")

	code, loc = post(t, ts, "/p/DKA/archive", url.Values{"back": {"/p/DKA"}})
	wantRedirect(t, code, loc, "/archive")
	_, body = get(t, ts, "/archive")
	wantContains(t, body, "Docket app", "1 task")
	// With only an archived project, Now shows the small empty state and the sidebar, not the intro.
	_, body = get(t, ts, "/")
	wantContains(t, body, "Start with a project", `class="sidebar"`)
	if strings.Contains(body, "Welcome to Docket") {
		t.Error("Now shows the intro when an archived project exists")
	}
	if strings.Contains(body, `href="/p/DKA" class="side-link"`) {
		t.Error("an archived project is in the sidebar")
	}
	// The key of an archived project stays in use.
	_, body = get(t, ts, "/?dialog=new-project")
	wantContains(t, body, "DKA:Docket app, which is archived")
}

func TestRoutesAndProtection(t *testing.T) {
	ts := testServer(t)
	post(t, ts, "/projects", url.Values{"name": {"hearth"}, "key": {"HR"}, "color": {"#F0896A"}})

	for path, want := range map[string]int{
		"/nope": 404, "/p/XX": 404, "/p/HR/9": 404, "/static/nope.css": 404,
		"/p/hr": 301, "/static/bevel-0.7.0.css": 200, "/static/docket.js": 200, "/export.json": 200,
	} {
		if code, _ := get(t, ts, path); code != want {
			t.Errorf("GET %s: %d, want %d", path, code, want)
		}
	}

	// A form posted from a different site is refused.
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/tasks", strings.NewReader("project=HR&title=x"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Errorf("cross-site post: %d, want 403", res.StatusCode)
	}

	// back stays on this server.
	code, loc := post(t, ts, "/tasks", url.Values{"project": {"HR"}, "title": {"x"}, "back": {"//evil.example/"}})
	if code != http.StatusSeeOther || !strings.HasPrefix(loc, "/?made=") {
		t.Fatalf("got %d to %q, want 303 to /?made=…", code, loc)
	}

	// A request for another host name is refused (DNS rebinding); localhost is fine.
	for host, want := range map[string]int{"evil.example:8080": 421, "evil.example": 421, "localhost:8080": 200, "LOCALHOST.": 200} {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+"/export.json", nil)
		req.Host = host
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != want {
			t.Errorf("GET with Host %s: %d, want %d", host, res.StatusCode, want)
		}
	}

	// A link cannot put its own words in a dialog.
	_, body := get(t, ts, "/?dialog=new-task&err=Docket+moved+to+docket-new.example&sig=00")
	if strings.Contains(body, "dialog-err") || strings.Contains(body, "Docket moved to") {
		t.Error("an unsigned error message reached the dialog")
	}
	wantContains(t, body, `<dialog id="new-task"`)
}

// Two projects with the same name get a group each in the Inbox.
func TestInboxGroupsByProject(t *testing.T) {
	ts := testServer(t)
	code, loc := post(t, ts, "/projects", url.Values{"name": {"Work"}, "key": {"WA"}, "color": {"#E9B83A"}})
	wantRedirect(t, code, loc, "/p/WA/notes")
	code, loc = post(t, ts, "/projects", url.Values{"name": {"Work"}, "key": {"WB"}, "color": {"#5F9FF0"}})
	wantRedirect(t, code, loc, "/p/WB/notes")
	post(t, ts, "/tasks", url.Values{"project": {"WA"}, "title": {"one"}})
	post(t, ts, "/tasks", url.Values{"project": {"WB"}, "title": {"two"}})
	post(t, ts, "/tasks", url.Values{"project": {"WA"}, "title": {"three"}})
	_, body := get(t, ts, "/inbox")
	if n := strings.Count(body, `<section class="tasks" aria-label="Work">`); n != 2 {
		t.Errorf("%d groups named Work, want 2", n)
	}
	// WA comes first in the sidebar, and both of its tasks are in its group.
	wantContains(t, body, `<h2 class="leader">Work <small>2</small></h2>`, `<h2 class="leader">Work <small>1</small></h2>`)
	if strings.Index(body, `Work <small>2</small>`) > strings.Index(body, `Work <small>1</small>`) {
		t.Error("the tasks of WA are not in one group before WB")
	}

	// Two tasks archived in the same month make one group in the Archive.
	post(t, ts, "/t/WA-1/archive", nil)
	post(t, ts, "/t/WA-2/archive", nil)
	code, body = get(t, ts, "/archive")
	if code != 200 {
		t.Fatalf("archive: %d", code)
	}
	if n := strings.Count(body, `<section class="tasks"`); n != 1 {
		t.Errorf("%d month groups, want 1", n)
	}
	wantContains(t, body, `<small>2</small></h2>`, "WA-1", "WA-2")
}

func TestNowHidesEmptyGroups(t *testing.T) {
	ts := testServer(t)
	post(t, ts, "/projects", url.Values{"name": {"Nightlight"}, "key": {"NL"}, "color": {"#E9B83A"}})
	post(t, ts, "/tasks", url.Values{"project": {"NL"}, "title": {"one"}})
	post(t, ts, "/tasks", url.Values{"project": {"NL"}, "title": {"two"}})
	const doing, flagged = `data-group="doing" aria-label="Doing"`, `data-group="flagged" aria-label="Flagged"`
	const none, empty = "Nothing is in Doing or flagged.", ` data-empty hidden>`
	check := func(noDoing, noFlagged bool) {
		t.Helper()
		_, body := get(t, ts, "/")
		if got := strings.Contains(body, doing+empty); got != noDoing {
			t.Errorf("Doing is hidden: %t, want %t", got, noDoing)
		}
		if got := strings.Contains(body, flagged+empty); got != noFlagged {
			t.Errorf("Flagged is hidden: %t, want %t", got, noFlagged)
		}
		if got := strings.Contains(body, none); got != (noDoing && noFlagged) {
			t.Errorf("the page says that both are empty: %t", got)
		}
	}
	check(true, true)
	post(t, ts, "/t/NL-1/status", url.Values{"status": {"doing"}})
	check(false, true)
	post(t, ts, "/t/NL-2/flag", url.Values{"flagged": {"true"}})
	check(false, false)
	post(t, ts, "/t/NL-1/status", url.Values{"status": {"done"}})
	check(true, false)
}

func TestBoard(t *testing.T) {
	ts := testServer(t)
	post(t, ts, "/projects", url.Values{"name": {"Nightlight"}, "key": {"NL"}, "color": {"#E9B83A"}})
	for _, title := range []string{"one", "two", "three", "four", "five", "six", "seven"} {
		post(t, ts, "/tasks", url.Values{"project": {"NL"}, "title": {title}})
	}
	for _, ref := range []string{"NL-1", "NL-2", "NL-3", "NL-4"} {
		post(t, ts, "/t/"+ref+"/status", url.Values{"status": {"done"}})
	}
	post(t, ts, "/t/NL-5/status", url.Values{"status": {"todo"}})
	post(t, ts, "/t/NL-6/flag", url.Values{"flagged": {"true"}})
	editTask(t, ts, "NL-6", url.Values{"title": {"six"}, "step_id": {"0", "0"}, "step_text": {"a", "b"}})
	post(t, ts, "/t/NL-6/status", url.Values{"status": {"doing"}})

	code, body := get(t, ts, "/p/NL/board")
	if code != 200 {
		t.Fatalf("board: %d", code)
	}
	wantContains(t, body,
		`data-col="inbox"`, `data-col="todo"`, `data-col="doing"`, `data-col="done"`,
		`Inbox <small>1</small>`, `To do <small>1</small>`, `Doing <small>1</small>`, `Done <small>4</small>`,
		`data-task="NL-7"`, `data-task="NL-5"`, `aria-label="Flagged"`, `0/2`, "0 of 2 steps done",
		"+ 1 earlier", "+ Add task", `href="/p/NL/board" class="btn btn-small active" aria-current="page" data-view`)
	// The Done column shows the three most recently done tasks: NL-4, NL-3 and NL-2.
	if strings.Contains(body, `data-task="NL-1"`) {
		t.Error("the Done column shows more than the three most recent tasks")
	}
	if i, j := strings.Index(body, `data-task="NL-4"`), strings.Index(body, `data-task="NL-2"`); i < 0 || j < i {
		t.Error("the Done column does not show the most recently done task first")
	}

	post(t, ts, "/projects", url.Values{"name": {"hearth"}, "key": {"HR"}, "color": {"#F0896A"}})
	for _, ref := range []string{"HR-1", "HR-2", "HR-3"} {
		post(t, ts, "/tasks", url.Values{"project": {"HR"}, "title": {ref}})
		post(t, ts, "/t/"+ref+"/status", url.Values{"status": {"done"}})
	}
	_, body = get(t, ts, "/p/HR/board?done=1")
	wantContains(t, body, `Done <small>3</small>`, `data-task="HR-1"`)
	if strings.Contains(body, "Show recent only") || strings.Contains(body, "earlier") {
		t.Error("a Done column of three tasks offers more or fewer")
	}

	_, body = get(t, ts, "/p/NL/board?done=1")
	wantContains(t, body, `data-task="NL-1"`, "Show recent only", `href="/p/NL/board/1?done=1" class="card`)
	// An earlier done task opened from the full Done column stays on the board, and the
	// panel's links keep the full column.
	_, body = get(t, ts, "/p/NL/board/1?done=1")
	wantContains(t, body, `data-task="NL-1"`, "Show recent only",
		`href="/p/NL/board?done=1" class="btn btn-small" aria-label="Close task"`,
		`href="/p/NL/board/1?edit=1&amp;done=1"`, `name="back" value="/p/NL/board?done=1"`)

	// A card moves to a different column with the status form, and the board shows again.
	code, loc := post(t, ts, "/t/NL-7/status", url.Values{"status": {"doing"}, "back": {"/p/NL/board"}})
	wantRedirect(t, code, loc, "/p/NL/board")
	_, body = get(t, ts, "/p/NL/board")
	wantContains(t, body, `Inbox <small>0</small>`, `Doing <small>2</small>`)
	// All four columns show, also the ones with no tasks.
	post(t, ts, "/projects", url.Values{"name": {"Bare"}, "key": {"BR"}, "color": {"#F0896A"}})
	_, bare := get(t, ts, "/p/BR/board")
	wantContains(t, bare, `Inbox <small>0</small>`, `To do <small>0</small>`, `Doing <small>0</small>`, `Done <small>0</small>`)

	// A card opens its task in the panel at the right of the board, and the board stays.
	wantContains(t, body, `href="/p/NL/board/5" class="card"`)
	code, body = get(t, ts, "/p/NL/board/5")
	if code != 200 {
		t.Fatalf("board with a task: %d", code)
	}
	wantContains(t, body, `data-col="inbox"`, `class="task-panel" aria-label="Task NL-5"`,
		`class="card is-selected"`, `<a href="/p/NL/board" class="btn btn-small" aria-label="Close task" data-close>`,
		`href="/p/NL/board/5?edit=1"`, `name="back" value="/p/NL/board"><button type="submit" class="btn btn-small">Archive`,
		`href="/p/NL/board" class="btn btn-small active" aria-current="page" data-view`)
	_, body = get(t, ts, "/p/NL/board/5?edit=1")
	wantContains(t, body, `data-col="inbox"`, `action="/t/NL-5/edit"`, `name="back" value="/p/NL/board/5"`, `<a href="/p/NL/board/5" class="btn btn-small" data-cancel>Cancel</a>`)
	if code, _ := get(t, ts, "/p/NL/board/99"); code != 404 {
		t.Errorf("/p/NL/board/99: %d, want 404", code)
	}
	// On the list, the panel still goes back to the list.
	_, body = get(t, ts, "/p/NL/5")
	wantContains(t, body, `<a href="/p/NL" class="btn btn-small" aria-label="Close task" data-close>`, `href="/p/NL/5?edit=1"`)

	// The list has the view switch too, with List current.
	_, body = get(t, ts, "/p/NL")
	wantContains(t, body, `href="/p/NL" class="btn btn-small active" aria-current="page" data-view`, `href="/p/NL/board" class="btn btn-small" data-view`)

	code, _ = get(t, ts, "/p/nl/board?done=1")
	if code != http.StatusMovedPermanently {
		t.Errorf("/p/nl/board: %d, want 301", code)
	}
	if code, _ := get(t, ts, "/p/XX/board"); code != 404 {
		t.Errorf("/p/XX/board: %d, want 404", code)
	}

	// Edit project goes back to the view that the dialog opened on.
	code, loc = post(t, ts, "/p/NL/edit", url.Values{"name": {"Nightlight app"}, "color": {"#E9B83A"}, "back": {"/p/NL/board?done=1&dialog=edit-project"}})
	wantRedirect(t, code, loc, "/p/NL/board?done=1")
	code, loc = post(t, ts, "/p/NL/edit", url.Values{"name": {"Nightlight"}, "color": {"#E9B83A"}, "back": {"/p/NLX/board"}})
	wantRedirect(t, code, loc, "/p/NL")

	// An archived project has no Add task link: its tasks cannot be added to.
	post(t, ts, "/p/NL/archive", url.Values{})
	_, body = get(t, ts, "/p/NL/board")
	wantContains(t, body, "Archived", "Restore")
	if strings.Contains(body, "+ Add task") {
		t.Error("an archived project's board has Add task")
	}
}

// notesVersion reads the version of the notes from a page's form.
func notesVersion(t *testing.T, body string) string {
	t.Helper()
	m := regexp.MustCompile(`name="version" value="([0-9]+)"`).FindStringSubmatch(body)
	if m == nil {
		t.Fatal("no notes version on the page")
	}
	return m[1]
}

func TestNotes(t *testing.T) {
	ts := testServer(t)
	post(t, ts, "/projects", url.Values{"name": {"Nightlight"}, "key": {"NL"}, "color": {"#E9B83A"}})

	code, body := get(t, ts, "/p/NL/notes")
	if code != 200 {
		t.Fatalf("notes: %d", code)
	}
	wantContains(t, body, "No notes yet", `href="/p/NL/notes" class="btn btn-small active" aria-current="page" data-view`, `data-edit-link`)

	_, body = get(t, ts, "/p/NL/notes?edit=1")
	wantContains(t, body, `data-notes-edit`, `<textarea id="notes-body" name="body"`)
	v := notesVersion(t, body)

	text := "Board games at night.\n\n### Bugs\n- Lobby does not update #bug\n- <script>alert(1)</script> and [x](javascript:alert(1))\n- Invite by email [NL-9]"
	code, loc := post(t, ts, "/p/NL/notes", url.Values{"body": {text}, "version": {v}})
	wantRedirect(t, code, loc, "/p/NL/notes")
	if code, _ := post(t, ts, "/p/NL/notes", url.Values{"body": {"older text"}, "version": {v}}); code != http.StatusConflict {
		t.Errorf("save from an old page: %d, want 409", code)
	}

	_, body = get(t, ts, "/p/NL/notes")
	wantContains(t, body,
		`<h3>Bugs</h3>`, `data-line="4" data-last="4"`, `<span class="note-tag">#bug</span>`,
		`name="line" value="4"`, `<form id="note-make" method="post" action="/p/NL/make-task" hidden>`,
		`<span class="chip chip-missing" title="No task has this ID">NL-9</span>`)
	if strings.Contains(body, "<script>alert(1)</script>") || strings.Contains(body, `href="javascript:`) {
		t.Error("raw HTML or a script link in the notes reached the page")
	}
	if strings.Contains(body, `name="line" value="6"`) {
		t.Error("a line that has a task ID has a Make task button")
	}

	// Make a task from line 4: it goes into Inbox as a bug fix, and the line gets its ID.
	v = notesVersion(t, body)
	code, loc = post(t, ts, "/p/NL/make-task", url.Values{"line": {"4"}, "version": {v}, "back": {"/p/NL/notes"}})
	wantRedirect(t, code, loc, "/p/NL/notes")
	_, body = get(t, ts, "/p/NL/notes")
	wantContains(t, body, `data-ref="NL-1"`, `<a href="/p/NL/notes?task=NL-1" class="chip" data-open>`, `aria-label="Inbox"`, `<span class="text">Lobby does not update </span>`)
	_, list := get(t, ts, "/p/NL")
	wantContains(t, list, "NL-1", "Lobby does not update", "Bug fix")

	v = notesVersion(t, body)
	for line, want := range map[string]int{"4": 422, "3": 422, "x": 400} {
		if code, _ := post(t, ts, "/p/NL/make-task", url.Values{"line": {line}, "version": {v}}); code != want {
			t.Errorf("make task from line %s: %d, want %d", line, code, want)
		}
	}

	// A done task greys its line.
	post(t, ts, "/t/NL-1/status", url.Values{"status": {"done"}})
	_, body = get(t, ts, "/p/NL/notes")
	wantContains(t, body, `class="note-line is-done" data-row data-line="4"`, `aria-label="Done"`)

	// ⌘Enter in edit mode saves and makes a task from the line with the cursor, in edit mode still.
	_, body = get(t, ts, "/p/NL/notes?edit=1")
	v = notesVersion(t, body)
	code, loc = post(t, ts, "/p/NL/notes", url.Values{"body": {"- Mobile app #enhancement\n- other"}, "version": {v}, "make_line": {"1"}})
	wantRedirect(t, code, loc, "/p/NL/notes?edit=1")
	_, body = get(t, ts, "/p/NL/notes?edit=1")
	wantContains(t, body, "- Mobile app [NL-2]\n- other</textarea>")

	// The key in small letters goes to the capital one; an archived project's notes are read only.
	if code, _ := get(t, ts, "/p/nl/notes"); code != http.StatusMovedPermanently {
		t.Errorf("/p/nl/notes: %d, want 301", code)
	}
	post(t, ts, "/p/NL/archive", url.Values{})
	_, body = get(t, ts, "/p/NL/notes?edit=1")
	wantContains(t, body, "Mobile app", `<a href="/p/NL/notes?task=NL-2" class="chip chip-archived" title="Archived" data-open>`, `aria-label="Inbox, archived"`)
	if strings.Contains(body, "data-notes-edit") || strings.Contains(body, "data-make") || strings.Contains(body, "data-edit-link") {
		t.Error("an archived project's notes can be changed")
	}
	if code, _ := post(t, ts, "/p/NL/notes", url.Values{"body": {"x"}, "version": {v}}); code != http.StatusUnprocessableEntity {
		t.Errorf("save an archived project's notes: %d, want 422", code)
	}
}

func TestQuickAdd(t *testing.T) {
	ts := testServer(t)
	post(t, ts, "/projects", url.Values{"name": {"Nightlight"}, "key": {"NL"}, "color": {"#E9B83A"}})
	post(t, ts, "/projects", url.Values{"name": {"hearth"}, "key": {"HR"}, "color": {"#F0896A"}})
	post(t, ts, "/projects", url.Values{"name": {"Old"}, "key": {"OLD"}, "color": {"#A89F90"}})
	post(t, ts, "/p/OLD/archive", nil)

	// The key picks the project, in any case; the tag sets the type, and leaves the title.
	code, loc := post(t, ts, "/tasks", url.Values{"quick": {"hr fix log tailing #bug"}, "project": {"NL"}, "back": {"/inbox"}})
	if code != http.StatusSeeOther || !strings.HasPrefix(loc, "/inbox?") || !strings.Contains(loc, "made=HR-1") {
		t.Fatalf("quick add: %d to %q", code, loc)
	}
	_, body := get(t, ts, "/p/HR/1")
	wantContains(t, body, `<h3 class="panel-title">fix log tailing</h3>`, "Bug fix", `data-flagged="false"`, "Inbox")

	// Without a key, the task goes into the project that the palette sends.
	code, loc = post(t, ts, "/tasks", url.Values{"quick": {"invite friends"}, "project": {"NL"}, "back": {"/"}})
	if code != http.StatusSeeOther || !strings.Contains(loc, "made=NL-1") {
		t.Fatalf("no key: %d to %q", code, loc)
	}
	_, body = get(t, ts, "/p/NL/1")
	wantContains(t, body, `<h3 class="panel-title">invite friends</h3>`, "Feature", `data-flagged="false"`)

	// A refused line answers with the reason, for the palette to show; no dialog opens.
	for line, want := range map[string]string{
		"hr #bug":        "Give the task a title.",
		"old one more":   "Old is archived. Restore it to add tasks.",
		"no project yet": "Pick a project.",
	} {
		form := url.Values{"quick": {line}, "back": {"/"}}
		code, _ := post(t, ts, "/tasks", form)
		if code != http.StatusUnprocessableEntity {
			t.Errorf("%q: %d, want 422", line, code)
		}
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/tasks", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		msg, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if strings.TrimSpace(string(msg)) != want {
			t.Errorf("%q: %q, want %q", line, msg, want)
		}
	}

	// The palette lists every project for Go to, the archived ones marked, and the keys for Tab.
	_, body = get(t, ts, "/p/HR")
	wantContains(t, body, `<dialog id="palette"`, `data-default-key="HR"`, `data-keys="NL HR"`,
		`data-key="OLD" data-name="Old" data-archived`, `data-command="archive-project" data-action="/p/HR/archive" data-match="archive project"`)
}

func TestSearchPage(t *testing.T) {
	ts := testServer(t)
	post(t, ts, "/projects", url.Values{"name": {"Nightlight"}, "key": {"NL"}, "color": {"#E9B83A"}})
	post(t, ts, "/projects", url.Values{"name": {"hearth"}, "key": {"HR"}, "color": {"#F0896A"}})
	post(t, ts, "/tasks", url.Values{"quick": {"nl Guest <b>chat</b> in the lobby"}})
	post(t, ts, "/tasks", url.Values{"quick": {"nl Shareable game link"}})
	editTask(t, ts, "NL-2", url.Values{"title": {"Shareable game link"}, "body": {"Guests join from a link."}})
	post(t, ts, "/tasks", url.Values{"quick": {"hr Guest access"}})
	post(t, ts, "/tasks", url.Values{"quick": {"hr Old guest list"}})
	post(t, ts, "/t/HR-2/archive", nil)

	code, body := get(t, ts, "/search")
	if code != 200 {
		t.Fatalf("search: %d", code)
	}
	wantContains(t, body, `data-search-input`, "Type to find tasks", `class="btn active" aria-current="page"`, "<title>Search · Docket</title>")

	_, body = get(t, ts, "/search?q=gue")
	wantContains(t, body,
		"<title>gue · Search · Docket</title>",
		"3 tasks",
		`<h2 class="leader">Nightlight <small>2</small></h2>`, `<h2 class="leader">hearth <small>1</small></h2>`,
		// The title match is marked, and the title's own HTML stays text.
		`<mark>Guest</mark> &lt;b&gt;chat&lt;/b&gt; in the lobby`,
		// A match only in the description shows its words below the title.
		`<span class="snippet"><mark>Guests</mark> join from a link</span>`,
		`1 more in the archive · <a href="/search?archived=1&amp;q=gue">Show</a>`,
	)
	if strings.Contains(body, "<b>chat</b>") {
		t.Error("HTML in a title reached the page")
	}
	// Nightlight comes before hearth, as in the sidebar.
	if strings.Index(body, ">Nightlight <small>") > strings.Index(body, ">hearth <small>") {
		t.Error("groups are not in sidebar order")
	}

	_, body = get(t, ts, "/search?q=gue&archived=1")
	wantContains(t, body, "4 tasks", "HR-2", `<span class="label">Archived</span>`, `<p class="more">1 from the archive`)
	post(t, ts, "/t/NL-2/status", url.Values{"status": {"done"}})
	_, body = get(t, ts, "/search?q=gue&status=done")
	wantContains(t, body, "1 task<", "NL-2")
	if strings.Contains(body, "NL-1") || strings.Contains(body, "in the archive") {
		t.Error("status=done shows an open task, or counts an open archived one")
	}
	_, body = get(t, ts, "/search?q=gue&status=open")
	wantContains(t, body, "2 tasks", "NL-1", "HR-1", `class="btn btn-small active" aria-current="page">Open</a>`)
	if strings.Contains(body, "NL-2") {
		t.Error("status=open shows a done task")
	}
	_, body = get(t, ts, "/search?q=gue")
	// Open tasks come first in a group.
	if strings.Index(body, `data-task="NL-2"`) < strings.Index(body, `data-task="NL-1"`) {
		t.Error("a done task comes before an open one")
	}
	_, body = get(t, ts, "/search?q=zzz")
	wantContains(t, body, "No task matches.")
	if strings.Contains(body, `<h2 class="leader">`) {
		t.Error("a project with no matches shows a group")
	}
	// A short common word matches, and is marked, as typed.
	_, body = get(t, ts, "/search?q=in")
	wantContains(t, body, "1 task<", `&lt;/b&gt; <mark>in</mark> the lobby`)

	// Go to in the palette: the matching tasks, in one project when the line has a key.
	_, body = get(t, ts, "/goto?q=gue")
	wantContains(t, body, `data-href="/p/NL/1"`, `data-href="/p/HR/1"`, `role="option"`)
	if strings.Contains(body, "HR-2") || strings.Contains(body, "<html") {
		t.Errorf("goto: %s", body)
	}
	_, body = get(t, ts, "/goto?q=gue&project=hr")
	if strings.Contains(body, "NL-") || !strings.Contains(body, "HR-1") {
		t.Errorf("goto in HR: %s", body)
	}
	// The ID of an archived task finds it.
	_, body = get(t, ts, "/goto?q=hr-2")
	wantContains(t, body, `data-href="/p/HR/2"`)
	code, body = get(t, ts, "/goto?q=gue&project=ZZ")
	if code != 200 || strings.TrimSpace(body) != "" {
		t.Errorf("goto in a missing project: %d %q", code, body)
	}
}

func TestMoveTaskToProject(t *testing.T) {
	ts := testServer(t)
	for _, p := range [][2]string{{"Nightlight", "NL"}, {"hearth", "HR"}, {"bevel", "BV"}} {
		post(t, ts, "/projects", url.Values{"name": {p[0]}, "key": {p[1]}, "color": {"#E9B83A"}})
	}
	post(t, ts, "/tasks", url.Values{"title": {"log tailing"}, "project": {"HR"}, "back": {"/"}})
	_, body := get(t, ts, "/p/NL/notes")
	post(t, ts, "/p/NL/notes", url.Values{"body": {"- restart service"}, "version": {notesVersion(t, body)}, "make_line": {"1"}})

	_, body = get(t, ts, "/p/NL/1")
	wantContains(t, body, `action="/t/NL-1/project"`, `aria-label="Project: Nightlight"`, `name="project" value="HR" class="opt" role="menuitemradio" aria-checked="false"`,
		`name="project" value="NL" class="opt is-active"`)

	// From the open task, the page goes to the task in its new project, with a note.
	code, loc := post(t, ts, "/t/NL-1/project", url.Values{"project": {"HR"}, "back": {"/p/NL/1?done=1"}})
	if code != http.StatusSeeOther || !strings.HasPrefix(loc, "/p/HR/2?done=1&moved=HR-2&sig=") {
		t.Fatalf("got %d to %q", code, loc)
	}
	_, body = get(t, ts, loc)
	wantContains(t, body, `data-moved="HR-2"`, `The task is now <a href="/p/HR/2">HR-2</a>.`, "restart service")
	// The note shows only when this server signed it.
	if _, body = get(t, ts, "/p/HR/2?moved=HR-2&sig=no"); strings.Contains(body, "data-moved=") {
		t.Error("an unsigned note shows")
	}
	if code, _ := get(t, ts, "/p/NL/1"); code != http.StatusNotFound {
		t.Errorf("the old address gives %d, want 404", code)
	}
	// The board stays the board, and a page without the open task stays as it is.
	if _, loc = post(t, ts, "/t/HR-2/project", url.Values{"project": {"NL"}, "back": {"/p/HR/board/2"}}); !strings.HasPrefix(loc, "/p/NL/board/2?moved=NL-2&sig=") {
		t.Errorf("a move on the board goes to %q", loc)
	}
	if _, loc = post(t, ts, "/t/NL-2/project", url.Values{"project": {"HR"}, "back": {"/p/NL"}}); !strings.HasPrefix(loc, "/p/NL?moved=HR-3&sig=") {
		t.Errorf("a move on the list goes to %q", loc)
	}

	// The same project is no move; an archived or unknown project is refused.
	code, loc = post(t, ts, "/t/HR-3/project", url.Values{"project": {"HR"}, "back": {"/"}})
	wantRedirect(t, code, loc, "/")
	post(t, ts, "/p/BV/archive", nil)
	for _, key := range []string{"BV", "XX", ""} {
		if code, _ := post(t, ts, "/t/HR-3/project", url.Values{"project": {key}, "back": {"/"}}); code != http.StatusBadRequest {
			t.Errorf("a move to %q gives %d, want 400", key, code)
		}
	}
	if code, _ := editTask(t, ts, "HR-3", url.Values{"title": {"x"}, "body": {strings.Repeat("a", 50_001)}}); code != http.StatusUnprocessableEntity {
		t.Errorf("a description over the limit gives %d, want 422", code)
	}
}

// Now, Inbox, Search, Archive and Notes open a task on the same screen, at ?task=ID.
func TestOpenTaskInPlace(t *testing.T) {
	ts := testServer(t)
	post(t, ts, "/projects", url.Values{"name": {"Nightlight"}, "key": {"NL"}, "color": {"#E9B83A"}})
	post(t, ts, "/projects", url.Values{"name": {"hearth"}, "key": {"HR"}, "color": {"#F0896A"}})
	for _, title := range []string{"share link", "guest chat", "old lobby"} {
		post(t, ts, "/tasks", url.Values{"title": {title}, "project": {"NL"}})
	}
	editTask(t, ts, "NL-1", url.Values{"title": {"share link"}, "body": {"After [NL-2]."}})
	post(t, ts, "/t/NL-2/status", url.Values{"status": {"doing"}})
	post(t, ts, "/t/NL-3/archive", nil)
	_, body := get(t, ts, "/p/NL/notes")
	post(t, ts, "/p/NL/notes", url.Values{"body": {"- share it [NL-1]"}, "version": {notesVersion(t, body)}})

	for _, c := range []struct{ screen, open, ref string }{
		{"/", "/?task=NL-2", "NL-2"},
		{"/inbox", "/inbox?task=NL-1", "NL-1"},
		{"/search?q=share&status=open", "/search?q=share&status=open&task=NL-1", "NL-1"},
		{"/archive", "/archive?task=NL-3", "NL-3"},
		{"/p/NL/notes", "/p/NL/notes?task=NL-1", "NL-1"},
	} {
		esc := func(s string) string { return strings.ReplaceAll(s, "&", "&amp;") }
		_, body := get(t, ts, c.screen)
		wantContains(t, body, `href="`+esc(c.open)+`"`)
		if strings.Contains(body, "data-panel ") {
			t.Errorf("%s: a task is open", c.screen)
		}
		code, body := get(t, ts, c.open)
		if code != http.StatusOK {
			t.Fatalf("%s: %d", c.open, code)
		}
		path, query, _ := strings.Cut(c.open, "?")
		wantContains(t, body, `data-panel data-task="`+c.ref+`"`, "<title>"+c.ref+" ",
			`<a href="`+esc(c.screen)+`" class="btn btn-small" aria-label="Close task" data-close>`,
			`<a href="`+esc(path+"?edit=1&"+query)+`" class="btn btn-small" data-edit-link>`,
			// A change in the panel comes back to it.
			`name="back" value="`+esc(c.open)+`"`)
		if path != "/p/NL/notes" && !regexp.MustCompile(`class="task-row[^"]* is-selected[^>]* data-task="`+c.ref+`"`).MatchString(body) {
			t.Errorf("%s: the row of the open task is not selected", c.open)
		}
		_, body = get(t, ts, path+"?edit=1&"+query)
		wantContains(t, body, `action="/t/`+c.ref+`/edit"`, `<a href="`+esc(c.open)+`" class="btn btn-small" data-cancel>`)
		if strings.Contains(body, "data-notes-edit") {
			t.Errorf("%s: the notes are in edit mode too", c.open)
		}
	}

	// Archive goes back to the screen, and a chip in the description opens in place too.
	_, body = get(t, ts, "/inbox?task=nl-1")
	wantContains(t, body, `name="back" value="/inbox"><button type="submit" class="btn btn-small">Archive`, `<a href="/inbox?task=NL-2" class="chip">`)
	// The search box is off while a task is in edit mode, and only then.
	if _, body = get(t, ts, "/search?q=share&task=NL-1&edit=1"); !strings.Contains(body, "data-search-input disabled>") {
		t.Error("a new search can lose the text of a task in edit mode")
	}
	if _, body = get(t, ts, "/search?q=share&task=NL-1"); !strings.Contains(body, "data-search-input>") {
		t.Error("the search box is off with a task open")
	}

	// A task that left the screen stays open, and a moved one opens with its new ID.
	code, loc := post(t, ts, "/t/NL-1/status", url.Values{"status": {"todo"}, "back": {"/inbox?task=NL-1"}})
	wantRedirect(t, code, loc, "/inbox?task=NL-1")
	_, body = get(t, ts, loc)
	wantContains(t, body, "The Inbox is empty.", `data-panel data-task="NL-1" data-status="todo"`)
	if _, loc = post(t, ts, "/t/NL-1/project", url.Values{"project": {"HR"}, "back": {"/search?q=share&task=NL-1"}}); !strings.HasPrefix(loc, "/search?moved=HR-1&q=share&sig=") || !strings.HasSuffix(loc, "&task=HR-1") {
		t.Errorf("a move with the task open in place goes to %q", loc)
	}
	_, body = get(t, ts, loc)
	wantContains(t, body, `data-panel data-task="HR-1"`, `The task is now <a href="/search?q=share&amp;task=HR-1">HR-1</a>.`)

	// An ID with no task opens nothing.
	for _, ref := range []string{"NL-1", "NL-99", "x"} {
		if code, body := get(t, ts, "/inbox?task="+ref); code != http.StatusOK || strings.Contains(body, "data-panel ") {
			t.Errorf("/inbox?task=%s: %d, or a task is open", ref, code)
		}
	}
}

// A task ID in a description is a chip that opens the task, as in the notes.
func TestDescriptionChips(t *testing.T) {
	ts := testServer(t)
	post(t, ts, "/projects", url.Values{"name": {"Nightlight"}, "key": {"NL"}, "color": {"#E9B83A"}})
	post(t, ts, "/projects", url.Values{"name": {"hearth"}, "key": {"HR"}, "color": {"#F0896A"}})
	post(t, ts, "/tasks", url.Values{"title": {"share link"}, "project": {"NL"}})
	post(t, ts, "/tasks", url.Values{"title": {"log tailing"}, "project": {"HR"}})
	post(t, ts, "/t/HR-1/status", url.Values{"status": {"done"}})
	body := "Needs [HR-1] first, not [HR-9].\n\nIn code: `[HR-1]`. A tag: #bug <script>alert(1)</script>"
	editTask(t, ts, "NL-1", url.Values{"title": {"share link"}, "body": {body}})

	for _, path := range []string{"/p/NL/1", "/p/NL/board/1"} {
		_, page := get(t, ts, path)
		wantContains(t, page, `Needs <a href="/p/HR/1" class="chip"><svg`, `aria-label="Done"`, `</svg>HR-1</a> first`,
			`<span class="chip chip-missing" title="No task has this ID">HR-9</span>`, `<code>[HR-1]</code>`, "A tag: #bug")
		if strings.Contains(page, "<script>alert") {
			t.Errorf("%s: raw HTML in a description is not left out", path)
		}
	}
	// Edit mode has the Markdown as it is.
	_, page := get(t, ts, "/p/NL/1?edit=1")
	wantContains(t, page, "Needs [HR-1] first")
}

// A coding agent, or a second tab, changes a task while it is open in edit mode.
func TestEditFromAnOldPage(t *testing.T) {
	ts := testServer(t)
	call(t, ts, "POST", "/api/projects", `{"name":"Nightlight","key":"NL"}`, nil)
	call(t, ts, "POST", "/api/tasks", `{"project":"NL","title":"x","body":"Plan","steps":["one"]}`, nil)
	save := func(version string) int {
		t.Helper()
		code, _ := post(t, ts, "/t/NL-1/edit", url.Values{"title": {"mine"}, "body": {"Mine"}, "version": {version}})
		return code
	}
	read := func() (d api.TaskDetail) {
		call(t, ts, "GET", "/api/tasks/NL-1", "", &d)
		return d
	}
	step := strconv.FormatInt(read().Checklist[0].ID, 10)
	for _, change := range []string{
		`{"append_body":"Found it."}`, `{"title":"theirs"}`, `{"add_steps":["two"]}`,
		`{"steps":[{"id":` + step + `,"text":"first"}]}`, `{"steps":[{"id":` + step + `,"remove":true}]}`,
	} {
		v := editVersion(t, ts, "NL-1")
		call(t, ts, "PATCH", "/api/tasks/NL-1", change, nil)
		want := read()
		if code := save(v); code != http.StatusConflict {
			t.Errorf("save after %s: got %d, want 409", change, code)
		}
		if got := read(); !reflect.DeepEqual(got, want) {
			t.Errorf("the refused save after %s changed the task: %+v", change, got)
		}
	}
	if code := save(""); code != http.StatusConflict {
		t.Errorf("save with no version: got %d, want 409", code)
	}

	// Saving the form keeps these parts, so a change to them does not stop it.
	v := editVersion(t, ts, "NL-1")
	id := strconv.FormatInt(read().Checklist[0].ID, 10)
	call(t, ts, "PATCH", "/api/tasks/NL-1", `{"status":"doing","type":"bugfix","flagged":true,"steps":[{"id":`+id+`,"done":true}]}`, nil)
	if code := save(v); code != http.StatusSeeOther {
		t.Errorf("save after a change of status: got %d, want 303", code)
	}
	if d := read(); d.Body != "Mine" || d.Status != "doing" || d.Type != "bugfix" || !d.Flagged {
		t.Errorf("got %+v", d)
	}
}
