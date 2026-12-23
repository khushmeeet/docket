package server

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/khushmeeet/docket/internal/api"
	"github.com/khushmeeet/docket/internal/store"
)

const pngHead = "\x89PNG\r\n\x1a\n"

// postImages sends the Add images form, with pairs of a file name and its data.
func postImages(t *testing.T, ts *httptest.Server, ref string, files ...string) (int, string, string) {
	t.Helper()
	var buf bytes.Buffer
	form := multipart.NewWriter(&buf)
	form.WriteField("back", "/p/NL/1")
	for i := 0; i < len(files); i += 2 {
		w, _ := form.CreateFormFile("image", files[i])
		io.WriteString(w, files[i+1])
	}
	form.Close()
	req, _ := http.NewRequest("POST", ts.URL+"/t/"+ref+"/images", &buf)
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, res.Header.Get("Location"), string(body)
}

func TestImages(t *testing.T) {
	ts := testServer(t)
	call(t, ts, "POST", "/api/projects", `{"name":"Nightlight","key":"NL"}`, nil)
	call(t, ts, "POST", "/api/tasks", `{"project":"NL","title":"one"}`, nil)

	code, loc, _ := postImages(t, ts, "NL-1", "a <b>.png", pngHead+"a", "b.png", pngHead+"b")
	wantRedirect(t, code, loc, "/p/NL/1")
	_, body := get(t, ts, "/p/NL/1")
	wantContains(t, body, `src="/images/1" alt="a &lt;b&gt;.png"`, `src="/images/2"`, `action="/t/NL-1/images/2/remove"`, `data-max="10485760"`)

	// The image itself.
	res, err := client.Get(ts.URL + "/images/1")
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if h := res.Header; string(data) != pngHead+"a" || h.Get("Content-Type") != "image/png" || h.Get("X-Content-Type-Options") != "nosniff" ||
		!strings.HasPrefix(h.Get("Content-Disposition"), "inline") || !strings.Contains(h.Get("Cache-Control"), "immutable") {
		t.Errorf("image: %q %v", data, h)
	}
	for _, p := range []string{"/images/99", "/images/x"} {
		if code, _ := get(t, ts, p); code != 404 {
			t.Errorf("%s: %d", p, code)
		}
	}

	// Refused forms add nothing.
	for _, c := range []struct {
		ref, name, data string
		want            int
	}{
		{"NL-1", "x.svg", "<svg/>", 422},
		{"NL-1", "", "", 422}, // no file picked
		{"NL-1", "big.png", pngHead + strings.Repeat("x", store.MaxImageSize), 422},
		{"NL-1", "huge.png", pngHead + strings.Repeat("x", maxImageForm+formOverhead), 413},
		{"NL-9", "a.png", pngHead, 404},
	} {
		if code, _, msg := postImages(t, ts, c.ref, c.name, c.data); code != c.want || msg == "" {
			t.Errorf("%s %s: got %d %q, want %d", c.ref, c.name, code, msg, c.want)
		}
	}

	if code, _ := post(t, ts, "/t/NL-1/images/99/remove", url.Values{}); code != 404 {
		t.Errorf("remove no image: %d", code)
	}
	code, loc = post(t, ts, "/t/NL-1/images/1/remove", url.Values{"back": {"/p/NL/1"}})
	wantRedirect(t, code, loc, "/p/NL/1")
	var d api.TaskDetail
	call(t, ts, "GET", "/api/tasks/NL-1", "", &d)
	if len(d.Images) != 1 || d.Images[0].Name != "b.png" || d.Images[0].URL != "/images/2" {
		t.Errorf("images %+v", d.Images)
	}
}

func TestAPIAddImage(t *testing.T) {
	ts := testServer(t)
	call(t, ts, "POST", "/api/projects", `{"name":"Nightlight","key":"NL"}`, nil)
	call(t, ts, "POST", "/api/tasks", `{"project":"NL","title":"one"}`, nil)
	// An image of exactly the limit, which is more than other requests can have.
	full := pngHead + strings.Repeat("x", store.MaxImageSize-len(pngHead))
	var d api.TaskDetail
	if code := call(t, ts, "POST", "/api/tasks/NL-1/images?name=full.png", full, &d); code != 200 || len(d.Images) != 1 || d.Images[0].Size != len(full) {
		t.Errorf("full: %d %+v", code, d.Images)
	}
	for _, c := range []struct {
		path, body string
		want       int
	}{
		{"/api/tasks/NL-1/images", full + "x", 413},
		{"/api/tasks/NL-1/images", "text", 422},
		{"/api/tasks/NL-1/images", "", 422},
		{"/api/tasks/NL-9/images", pngHead, 404},
	} {
		var e api.Error
		if code := call(t, ts, "POST", c.path, c.body, &e); code != c.want || e.Error == "" {
			t.Errorf("%s: got %d %q, want %d", c.path, code, e.Error, c.want)
		}
	}
	if code := call(t, ts, "POST", "/api/tasks/NL-1/images", pngHead, nil, "Sec-Fetch-Site", "cross-site"); code != 403 {
		t.Errorf("from a different site: %d", code)
	}
}
