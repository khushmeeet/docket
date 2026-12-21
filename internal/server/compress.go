package server

import (
	"compress/gzip"
	"io"
	"net/http"
	"strings"
	"sync"
)

// gzipWriters are used again, because each one holds a large buffer. The fastest level
// makes a long list about ten times smaller, and more work gains little.
var gzipWriters = sync.Pool{New: func() any {
	zw, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
	return zw
}}

// compress sends pages and the export with gzip when the browser accepts it. Static
// files stay as they are: the browser keeps them, and their ETag names the plain bytes.
func compress(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/static/") {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Add("Vary", "Accept-Encoding")
		if r.Method == http.MethodHead || !acceptsGzip(r.Header.Values("Accept-Encoding")) {
			next.ServeHTTP(w, r)
			return
		}
		cw := &compressWriter{ResponseWriter: w}
		next.ServeHTTP(cw, r)
		// Not deferred: after a panic, logRequests sends an error page in plain text.
		cw.close()
	})
}

// acceptsGzip tells if an Accept-Encoding header names gzip, and not with q=0.
func acceptsGzip(headers []string) bool {
	for _, part := range strings.Split(strings.Join(headers, ","), ",") {
		name, params, _ := strings.Cut(part, ";")
		if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
			continue
		}
		q, ok := strings.CutPrefix(strings.ToLower(strings.ReplaceAll(params, " ", "")), "q=")
		return !ok || strings.Trim(q, "0.") != ""
	}
	return false
}

// compressWriter compresses the body if it is HTML or JSON. It decides when the
// handler sends the status, because the handler sets the content type before that.
type compressWriter struct {
	http.ResponseWriter
	zw    *gzip.Writer // nil when the body goes out as it is
	wrote bool
}

func (w *compressWriter) WriteHeader(status int) {
	if !w.wrote {
		w.wrote = true
		h := w.Header()
		ctype, _, _ := strings.Cut(h.Get("Content-Type"), ";")
		redirect := status >= 300 && status < 400
		if !redirect && status != http.StatusNoContent && (ctype == "text/html" || ctype == "application/json") {
			h.Set("Content-Encoding", "gzip")
			h.Del("Content-Length")
			w.zw = gzipWriters.Get().(*gzip.Writer)
			w.zw.Reset(w.ResponseWriter)
		}
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *compressWriter) Write(b []byte) (int, error) {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	if w.zw != nil {
		return w.zw.Write(b)
	}
	return w.ResponseWriter.Write(b)
}

func (w *compressWriter) close() {
	if w.zw != nil {
		_ = w.zw.Close()
		gzipWriters.Put(w.zw)
	}
}
