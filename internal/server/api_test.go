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

func TestAPIMoveToTheSameProject(t *testing.T) {
	ts := testServer(t)
	call(t, ts, "POST", "/api/projects", `{"name":"Nightlight","key":"NL"}`, nil)
	call(t, ts, "POST", "/api/tasks", `{"project":"NL","title":"x"}`, nil)
	var d api.TaskDetail
	if got := call(t, ts, "POST", "/api/tasks/NL-1/move", `{"project":"nl"}`, &d); got != 200 || d.ID != "NL-1" {
		t.Errorf("got %d %q", got, d.ID)
	}
}
