package server

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/khushmeeet/docket/internal/api"
	"github.com/khushmeeet/docket/internal/store"
)

const pngHead = "\x89PNG\r\n\x1a\n"

// postImages sends the Add images form for a task with this lasting ID, with pairs of a file name and its data.
func postImages(t *testing.T, ts *httptest.Server, id string, files ...string) (int, string, string) {
	t.Helper()
	var buf bytes.Buffer
	form := multipart.NewWriter(&buf)
	form.WriteField("back", "/p/NL/1")
	for i := 0; i < len(files); i += 2 {
		w, _ := form.CreateFormFile("image", files[i])
		io.WriteString(w, files[i+1])
	}
	form.Close()
	req, _ := http.NewRequest("POST", ts.URL+"/tasks/"+id+"/images", &buf)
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

	code, loc, _ := postImages(t, ts, "1", "a <b>.png", pngHead+"a", "b.png", pngHead+"b")
	wantRedirect(t, code, loc, "/p/NL/1")
	var d api.TaskDetail
	call(t, ts, "GET", "/api/tasks/NL-1", "", &d)
	if len(d.Images) != 2 {
		t.Fatalf("images %+v", d.Images)
	}
	first, second := d.Images[0].URL, d.Images[1].URL
	_, body := get(t, ts, "/p/NL/1")
	wantContains(t, body, `src="`+first+`" alt="a &lt;b&gt;.png"`, `src="`+second+`"`, `action="/t/NL-1/images/2/remove"`, `action="/tasks/1/images"`, `data-image-viewer`, `data-viewer-close`, `data-max="512000"`)

	// The image itself.
	res, err := client.Get(ts.URL + first)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if h := res.Header; string(data) != pngHead+"a" || h.Get("Content-Type") != "image/png" || h.Get("X-Content-Type-Options") != "nosniff" ||
		!strings.HasPrefix(h.Get("Content-Disposition"), "inline") || !strings.Contains(h.Get("Cache-Control"), "immutable") ||
		h.Get("Cross-Origin-Resource-Policy") != "same-origin" {
		t.Errorf("image: %q %v", data, h)
	}
	// Without its version, or with that of an earlier image with the same ID, the browser
	// must not keep it.
	for _, p := range []string{"/images/1", "/images/1?v=5"} {
		res, err := client.Get(ts.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if c := res.Header.Get("Cache-Control"); res.StatusCode != 200 || c != "no-store" {
			t.Errorf("%s: %d, Cache-Control %q", p, res.StatusCode, c)
		}
	}
	for _, p := range []string{"/images/99", "/images/x"} {
		if code, _ := get(t, ts, p); code != 404 {
			t.Errorf("%s: %d", p, code)
		}
	}

	// Refused forms add nothing.
	for _, c := range []struct {
		id, name, data string
		want           int
	}{
		{"1", "x.svg", "<svg/>", 422},
		{"1", "", "", 422}, // no file picked
		{"1", "big.png", pngHead + strings.Repeat("x", store.MaxImageSize), 422},
		{"1", "huge.png", pngHead + strings.Repeat("x", maxImageForm+formOverhead), 413},
		{"99", "a.png", pngHead, 404},
		{"NL-1", "a.png", pngHead, 404},
	} {
		if code, _, msg := postImages(t, ts, c.id, c.name, c.data); code != c.want || msg == "" {
			t.Errorf("%s %s: got %d %q, want %d", c.id, c.name, code, msg, c.want)
		}
	}

	if code, _ := post(t, ts, "/t/NL-1/images/99/remove", url.Values{}); code != 404 {
		t.Errorf("remove no image: %d", code)
	}
	code, loc = post(t, ts, "/t/NL-1/images/1/remove", url.Values{"back": {"/p/NL/1"}})
	wantRedirect(t, code, loc, "/p/NL/1")
	call(t, ts, "GET", "/api/tasks/NL-1", "", &d)
	if len(d.Images) != 1 || d.Images[0].Name != "b.png" || d.Images[0].URL != second {
		t.Errorf("images %+v", d.Images)
	}
}

// moveDuringRead is an upload: when the server reads its data, it first moves the task.
type moveDuringRead struct {
	io.Reader
	move func()
}

func (m *moveDuringRead) Read(p []byte) (int, error) {
	if m.move != nil {
		m.move()
		m.move = nil
	}
	return m.Reader.Read(p)
}

func TestAPIAddImageToMovedTask(t *testing.T) {
	ts := testServer(t)
	call(t, ts, "POST", "/api/projects", `{"name":"Nightlight","key":"NL"}`, nil)
	call(t, ts, "POST", "/api/projects", `{"name":"Harbor","key":"HR"}`, nil)
	call(t, ts, "POST", "/api/tasks", `{"project":"NL","title":"one"}`, nil)

	// Directly on the handler, so that the move comes after it found the task.
	req := httptest.NewRequest("POST", "/api/tasks/NL-1/images?name=a.png", &moveDuringRead{strings.NewReader(pngHead), func() {
		if code := call(t, ts, "POST", "/api/tasks/NL-1/move", `{"project":"HR"}`, nil); code != 200 {
			t.Errorf("move: %d", code)
		}
	}})
	req.Host = ts.Listener.Addr().String()
	rec := httptest.NewRecorder()
	ts.Config.Handler.ServeHTTP(rec, req)
	var d api.TaskDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil || rec.Code != 200 || d.ID != "HR-1" || len(d.Images) != 1 {
		t.Errorf("got %d %s", rec.Code, rec.Body)
	}
}

// An upload that takes longer than the server's read time gets an answer that says so.
func TestSlowImageUpload(t *testing.T) {
	fast := testServer(t)
	call(t, fast, "POST", "/api/projects", `{"name":"Nightlight","key":"NL"}`, nil)
	call(t, fast, "POST", "/api/tasks", `{"project":"NL","title":"one"}`, nil)
	ts := httptest.NewUnstartedServer(fast.Config.Handler)
	ts.Config.ReadTimeout = 300 * time.Millisecond
	ts.Start()
	defer ts.Close()

	conn, err := net.Dial("tcp", ts.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	// The start of a form, and then nothing.
	fmt.Fprintf(conn, "POST /tasks/1/images HTTP/1.1\r\nHost: %s\r\nSec-Fetch-Site: same-origin\r\n"+
		"Content-Type: multipart/form-data; boundary=x\r\nContent-Length: 5000\r\n\r\n"+
		"--x\r\nContent-Disposition: form-data; name=\"image\"; filename=\"a.png\"\r\n\r\n"+pngHead, ts.Listener.Addr())
	res, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if body, _ := io.ReadAll(res.Body); res.StatusCode != 400 || !strings.Contains(string(body), "took too long") {
		t.Errorf("got %d %q", res.StatusCode, body)
	}
}

func TestAPIAddImage(t *testing.T) {
	ts := testServer(t)
	call(t, ts, "POST", "/api/projects", `{"name":"Nightlight","key":"NL"}`, nil)
	call(t, ts, "POST", "/api/tasks", `{"project":"NL","title":"one"}`, nil)
	// An image of exactly the limit.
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
