package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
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
	wantContains(t, body, "Start with a project", `data-open-dialog="new-project"`)
	_, body = get(t, ts, "/?dialog=new-task")
	wantContains(t, body, "Make a project first")
}

func TestProjectsAndTasks(t *testing.T) {
	ts := testServer(t)

	code, loc := post(t, ts, "/projects", url.Values{"name": {"Nightlight"}, "key": {"nl"}, "color": {"#E9B83A"}, "back": {"/"}})
	wantRedirect(t, code, loc, "/p/NL")

	// A key in use reopens the dialog with the reason and the typed values.
	code, loc = post(t, ts, "/projects", url.Values{"name": {"Night"}, "key": {"NL"}, "color": {"#E9B83A"}, "back": {"/inbox"}})
	if code != http.StatusSeeOther || !strings.HasPrefix(loc, "/inbox?") || !strings.Contains(loc, "dialog=new-project") {
		t.Fatalf("got %d to %q", code, loc)
	}
	_, body := get(t, ts, loc)
	wantContains(t, body, "NL is in use by Nightlight.", `value="Night"`, `<dialog id="new-project" class="dialog" aria-labelledby="np-head" open>`)

	code, loc = post(t, ts, "/tasks", url.Values{"project": {"NL"}, "title": {"Shareable link"}, "type": {"bugfix"}, "back": {"/p/NL"}})
	wantRedirect(t, code, loc, "/p/NL")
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
	post(t, ts, "/t/NL-1/flag", url.Values{"flagged": {"true"}, "back": {"/"}})
	_, body = get(t, ts, "/")
	wantContains(t, body, `<h2 class="leader">Doing <small>1</small></h2>`, `aria-label="Flagged"`, "Nightlight")

	code, _ = post(t, ts, "/t/NL-1/edit", url.Values{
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
	code, _ = post(t, ts, "/t/NL-1/edit", url.Values{"title": {""}, "back": {"/p/NL/1"}})
	if code != http.StatusUnprocessableEntity {
		t.Errorf("edit with no title: %d, want 422", code)
	}
	_, body = get(t, ts, "/p/NL/1?edit=1")
	wantContains(t, body, `data-edit`, `name="step_text"`, `value="Session token"`)

	code, loc = post(t, ts, "/t/NL-1/archive", url.Values{"back": {"/p/NL"}})
	wantRedirect(t, code, loc, "/p/NL")
	_, body = get(t, ts, "/archive")
	wantContains(t, body, "NL-1", "Restore")
	post(t, ts, "/t/NL-1/restore", url.Values{"back": {"/archive"}})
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
	post(t, ts, "/tasks", url.Values{"project": {"DKA"}, "title": {"First"}})
	_, body = get(t, ts, "/p/DKA")
	wantContains(t, body, "Locked, because Docket app has tasks.")

	code, loc = post(t, ts, "/p/DKA/archive", url.Values{"back": {"/p/DKA"}})
	wantRedirect(t, code, loc, "/archive")
	_, body = get(t, ts, "/archive")
	wantContains(t, body, "Docket app", "1 task")
	_, body = get(t, ts, "/")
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
	wantRedirect(t, code, loc, "/")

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
	wantRedirect(t, code, loc, "/p/WA")
	code, loc = post(t, ts, "/projects", url.Values{"name": {"Work"}, "key": {"WB"}, "color": {"#5F9FF0"}})
	wantRedirect(t, code, loc, "/p/WB")
	post(t, ts, "/tasks", url.Values{"project": {"WA"}, "title": {"one"}})
	post(t, ts, "/tasks", url.Values{"project": {"WB"}, "title": {"two"}})
	_, body := get(t, ts, "/inbox")
	if n := strings.Count(body, `<section class="tasks" aria-label="Work">`); n != 2 {
		t.Errorf("%d groups named Work, want 2", n)
	}
}
