package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/khushmeeet/docket/internal/api"
)

// call sends a request to the JSON API, reads the answer into out, and gives the status.
func call(t *testing.T, ts *httptest.Server, method, path, body string, out any, header ...string) int {
	t.Helper()
	req, _ := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			t.Fatalf("%s %s gave %d and no JSON: %s", method, path, res.StatusCode, b)
		}
	}
	return res.StatusCode
}

func TestAPIErrors(t *testing.T) {
	ts := testServer(t)
	call(t, ts, "POST", "/api/projects", `{"name":"Nightlight","key":"NL"}`, nil)
	for _, c := range []struct {
		method, path, body string
		want               int
	}{
		{"GET", "/api/nope", "", 404},
		{"DELETE", "/api/tasks/NL-1", "", 404},
		{"GET", "/api/tasks/NL-1", "", 404},
		{"GET", "/api/tasks?project=ZZ", "", 404},
		{"GET", "/api/tasks?status=nope", "", 422},
		{"GET", "/api/search?q=x&status=nope", "", 422},
		{"POST", "/api/tasks", `{"project":"NL","title":" "}`, 422},
		{"POST", "/api/tasks", `{"project":"NL","titel":"x"}`, 400},
		{"POST", "/api/tasks", `not JSON`, 400},
		{"POST", "/api/projects", `{"name":"Night","key":"NL"}`, 422},
		{"PUT", "/api/projects/NL/notes", `{"body":"x","version":1}`, 409},
	} {
		var e api.Error
		if got := call(t, ts, c.method, c.path, c.body, &e); got != c.want || e.Error == "" {
			t.Errorf("%s %s %s: got %d %q, want %d", c.method, c.path, c.body, got, e.Error, c.want)
		}
	}
}

// The API has the same protection as the forms: a different site cannot change anything.
func TestAPIRefusesOtherSites(t *testing.T) {
	ts := testServer(t)
	body := `{"name":"Evil","key":"EV"}`
	if got := call(t, ts, "POST", "/api/projects", body, nil, "Sec-Fetch-Site", "cross-site"); got != http.StatusForbidden {
		t.Errorf("a cross-site request: got %d", got)
	}
	if got := call(t, ts, "POST", "/api/projects", body, nil, "Origin", "https://evil.example"); got != http.StatusForbidden {
		t.Errorf("a request with a different origin: got %d", got)
	}
	var out api.Projects
	call(t, ts, "GET", "/api/projects", "", &out)
	if out.Projects == nil || len(out.Projects) != 0 {
		t.Errorf("projects: %v", out.Projects)
	}
}

// Each part can change alone, and a change with no parts leaves the task as it is.
func TestAPIChangeOnePart(t *testing.T) {
	ts := testServer(t)
	call(t, ts, "POST", "/api/projects", `{"name":"Nightlight","key":"NL"}`, nil)
	call(t, ts, "POST", "/api/tasks", `{"project":"NL","title":"x"}`, nil)
	var before, d api.TaskDetail
	for _, c := range []struct {
		body string
		ok   func() bool
	}{
		{`{"title":"y"}`, func() bool { return d.Title == "y" }},
		{`{"type":"bugfix"}`, func() bool { return d.Type == "bugfix" }},
		{`{"status":"todo"}`, func() bool { return d.Status == "todo" }},
		{`{"flagged":true}`, func() bool { return d.Flagged }},
		{`{"body":"Text"}`, func() bool { return d.Body == "Text" }},
		{`{"append_body":"More"}`, func() bool { return d.Body == "Text\n\nMore" }},
		{`{"add_steps":["one"]}`, func() bool { return len(d.Checklist) == 1 }},
	} {
		if got := call(t, ts, "PATCH", "/api/tasks/NL-1", c.body, &d); got != 200 || !c.ok() {
			t.Errorf("%s: got %d %+v", c.body, got, d)
		}
	}
	call(t, ts, "GET", "/api/tasks/NL-1", "", &before)
	if got := call(t, ts, "PATCH", "/api/tasks/NL-1", `{}`, &d); got != 200 || !d.UpdatedAt.Equal(before.UpdatedAt) {
		t.Errorf("a change with no parts: got %d, updated %v, was %v", got, d.UpdatedAt, before.UpdatedAt)
	}
}

func TestAPISearchLimit(t *testing.T) {
	ts := testServer(t)
	call(t, ts, "POST", "/api/projects", `{"name":"Nightlight","key":"NL"}`, nil)
	for range 3 {
		call(t, ts, "POST", "/api/tasks", `{"project":"NL","title":"x"}`, nil)
	}
	for limit, want := range map[string]int{"1": 1, "2": 2, "0": 3, "-1": 3, "x": 3, "": 3} {
		var out api.SearchResult
		if got := call(t, ts, "GET", "/api/search?q=x&limit="+limit, "", &out); got != 200 || len(out.Tasks) != want || out.Total != 3 {
			t.Errorf("limit %q: got %d, %d of %d tasks, want %d", limit, got, len(out.Tasks), out.Total, want)
		}
	}
}

func TestAPIMoveToTheSameProject(t *testing.T) {
	ts := testServer(t)
	call(t, ts, "POST", "/api/projects", `{"name":"Nightlight","key":"NL"}`, nil)
	call(t, ts, "POST", "/api/tasks", `{"project":"NL","title":"x"}`, nil)
	var d api.TaskDetail
	if got := call(t, ts, "POST", "/api/tasks/NL-1/move", `{"project":"nl"}`, &d); got != 200 || d.ID != "NL-1" {
		t.Errorf("got %d %q", got, d.ID)
	}
}
