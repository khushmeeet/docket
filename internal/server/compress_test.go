package server

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCompress(t *testing.T) {
	h := compress(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/page":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
		case "/export.json":
			w.Header().Set("Content-Type", "application/json") // no WriteHeader, as the export
		case "/error":
			http.Error(w, "body", http.StatusBadRequest)
			return
		case "/move":
			http.Redirect(w, r, "/page", http.StatusSeeOther)
			return
		case "/static/x.html":
			w.Header().Set("Content-Type", "text/html")
		}
		_, _ = io.WriteString(w, "body")
	}))
	for _, tc := range []struct {
		path, accept string
		status       int
		zipped       bool
	}{
		{"/page", "gzip, deflate, br", 404, true},
		{"/page", "br;q=1.0, GZIP; q=0.5", 404, true},
		{"/page", "", 404, false},
		{"/page", "br", 404, false},
		{"/page", "gzip;q=0", 404, false},
		{"/page", "gzip; q=0.0", 404, false},
		{"/export.json", "gzip", 200, true},
		{"/error", "gzip", 400, false},
		{"/move", "gzip", 303, false},
		{"/static/x.html", "gzip", 200, false},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		if tc.accept != "" {
			req.Header.Set("Accept-Encoding", tc.accept)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != tc.status {
			t.Errorf("%s: status %d, want %d", tc.path, rec.Code, tc.status)
		}
		if got := rec.Header().Get("Content-Encoding") == "gzip"; got != tc.zipped {
			t.Errorf("%s with Accept-Encoding %q: gzip %v, want %v", tc.path, tc.accept, got, tc.zipped)
			continue
		}
		if tc.zipped {
			zr, err := gzip.NewReader(rec.Body)
			if err != nil {
				t.Fatal(err)
			}
			if body, err := io.ReadAll(zr); err != nil || string(body) != "body" {
				t.Errorf("%s: body %q, error %v", tc.path, body, err)
			}
		}
	}
}
