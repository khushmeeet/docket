// Package server is Docket's web interface: server-made HTML pages and plain form posts.
package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/khushmeeet/docket/internal/store"
	"github.com/khushmeeet/docket/web"
)

// Server serves the Docket pages.
type Server struct {
	store  *store.Store
	log    *slog.Logger
	pages  map[string]*template.Template
	static map[string]staticFile
}

type staticFile struct {
	body  []byte
	etag  string
	ctype string
}

var pageNames = []string{"now", "inbox", "archive", "project", "notfound"}

// New parses the templates and reads the static files from the embedded web.FS.
func New(st *store.Store, log *slog.Logger) (*Server, error) {
	s := &Server{store: st, log: log, pages: map[string]*template.Template{}, static: map[string]staticFile{}}
	base, err := template.New("").Funcs(funcs).ParseFS(web.FS, "templates/layout.html", "templates/parts.html")
	if err != nil {
		return nil, err
	}
	for _, name := range pageNames {
		t, err := template.Must(base.Clone()).ParseFS(web.FS, "templates/"+name+".html")
		if err != nil {
			return nil, err
		}
		s.pages[name] = t
	}
	err = fs.WalkDir(web.FS, "static", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		body, err := fs.ReadFile(web.FS, p)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(body)
		ctype := mime.TypeByExtension(path.Ext(p))
		if ctype == "" {
			ctype = "application/octet-stream"
		}
		s.static["/"+p] = staticFile{body: body, etag: `"` + hex.EncodeToString(sum[:8]) + `"`, ctype: ctype}
		return nil
	})
	return s, err
}

// Handler gives the HTTP handler with all routes, behind cross-origin protection:
// Docket has no sign-in, so a different site must not be able to post forms to it.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.nowPage)
	mux.HandleFunc("GET /inbox", s.inboxPage)
	mux.HandleFunc("GET /archive", s.archivePage)
	mux.HandleFunc("GET /p/{key}", s.projectPage)
	mux.HandleFunc("GET /p/{key}/{seq}", s.projectPage)
	mux.HandleFunc("GET /export.json", s.export)
	mux.HandleFunc("GET /static/", s.serveStatic)
	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/static/icon.svg", http.StatusMovedPermanently)
	})

	mux.HandleFunc("POST /projects", s.createProject)
	mux.HandleFunc("POST /p/{key}/{action}", s.projectAction)
	mux.HandleFunc("POST /tasks", s.createTask)
	mux.HandleFunc("POST /t/{ref}/{action}", s.taskAction)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { s.notFound(w, r) })

	return s.logRequests(securityHeaders(http.NewCrossOriginProtection().Handler(mux)))
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		// No requests to other servers: everything comes from this one. Inline style
		// attributes carry the project colors.
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'; form-action 'self'; base-uri 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		defer func() {
			if v := recover(); v != nil {
				s.log.Error("panic", "method", r.Method, "path", r.URL.Path, "error", v)
				http.Error(rec, "Internal server error", http.StatusInternalServerError)
			}
			if !strings.HasPrefix(r.URL.Path, "/static/") {
				s.log.Info("request", "method", r.Method, "path", r.URL.RequestURI(), "status", rec.status, "ms", time.Since(start).Milliseconds())
			}
		}()
		next.ServeHTTP(rec, r)
	})
}

func (s *Server) serveStatic(w http.ResponseWriter, r *http.Request) {
	f, ok := s.static[r.URL.Path]
	if !ok {
		s.notFound(w, r)
		return
	}
	w.Header().Set("Content-Type", f.ctype)
	w.Header().Set("ETag", f.etag)
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(f.body))
}

// page is the data of every page: the sidebar and the dialogs, and Data for the page itself.
type page struct {
	Title string
	URI   string // the current path and query, which forms send back as "back"
	Nav   string // now, inbox, archive, or a project key

	Projects   []store.Project // the sidebar
	InboxCount int
	NowCount   int

	// Dialogs
	Dialog       string // the dialog that is open when the page loads
	Err          string
	ErrField     string
	Form         url.Values
	UsedKeys     string // all keys in use, for the key check in the project dialogs
	Colors       []store.Color
	NewColor     string         // the first color that no project uses
	NewTaskKey   string         // the project that the New task dialog selects
	EditProject  *store.Project // the project of the Edit project dialog
	EditUsedKeys string

	Data any
}

func (s *Server) newPage(r *http.Request, title, nav string) (*page, error) {
	ctx := r.Context()
	all, err := s.store.AllProjects(ctx)
	if err != nil {
		return nil, err
	}
	inbox, now, err := s.store.ViewCounts(ctx)
	if err != nil {
		return nil, err
	}
	q := r.URL.Query()
	p := &page{
		Title: title, URI: r.URL.RequestURI(), Nav: nav,
		InboxCount: inbox, NowCount: now,
		Dialog: q.Get("dialog"), Err: q.Get("err"), ErrField: q.Get("field"), Form: q,
		Colors: store.Colors,
	}
	used := map[string]bool{}
	var keys []string
	for _, pr := range all {
		used[strings.ToUpper(pr.Color)] = true
		name := pr.Name
		if pr.Archived() {
			name += ", which is archived"
		} else {
			p.Projects = append(p.Projects, pr)
		}
		keys = append(keys, pr.Key+":"+strings.NewReplacer(":", " ", ";", " ").Replace(name))
	}
	p.UsedKeys = strings.Join(keys, ";")
	p.NewColor = store.Colors[0].Hex
	for _, c := range store.Colors {
		if !used[c.Hex] {
			p.NewColor = c.Hex
			break
		}
	}
	if len(p.Projects) > 0 {
		p.NewTaskKey = p.Projects[0].Key
	}
	for _, pr := range p.Projects {
		if pr.Key == nav {
			p.NewTaskKey = pr.Key
		}
	}
	if k := q.Get("project"); k != "" {
		p.NewTaskKey = k
	}
	return p, nil
}

func (s *Server) render(w http.ResponseWriter, status int, name string, p *page) {
	var buf bytes.Buffer
	if err := s.pages[name].ExecuteTemplate(&buf, "layout", p); err != nil {
		s.log.Error("render", "page", name, "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}

func (s *Server) serverError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, context.Canceled) {
		return
	}
	s.log.Error("server error", "method", r.Method, "path", r.URL.Path, "error", err)
	http.Error(w, "Internal server error", http.StatusInternalServerError)
}

func (s *Server) notFound(w http.ResponseWriter, r *http.Request) {
	p, err := s.newPage(r, "Not found", "")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	s.render(w, http.StatusNotFound, "notfound", p)
}

// back is where a form goes after it is done: a path on this server, or else Now.
func back(r *http.Request) string {
	b := r.FormValue("back")
	if !strings.HasPrefix(b, "/") || strings.HasPrefix(b, "//") || strings.HasPrefix(b, "/\\") {
		return "/"
	}
	u, err := url.Parse(b)
	if err != nil {
		return "/"
	}
	q := u.Query()
	for _, k := range dialogParams {
		q.Del(k)
	}
	u.RawQuery = q.Encode()
	return u.RequestURI()
}

func redirect(w http.ResponseWriter, r *http.Request, to string) {
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// reopenDialog goes back to the page with the dialog open, the user's input in it,
// and the reason the server refused it.
func reopenDialog(w http.ResponseWriter, r *http.Request, dialog string, err error, fields ...string) {
	u, _ := url.Parse(back(r))
	q := u.Query()
	q.Set("dialog", dialog)
	var v *store.ValidationError
	if errors.As(err, &v) {
		q.Set("err", v.Msg)
		q.Set("field", v.Field)
	} else {
		q.Set("err", fmt.Sprint(err))
	}
	for _, f := range fields {
		q.Set(f, r.FormValue(f))
	}
	u.RawQuery = q.Encode()
	redirect(w, r, u.RequestURI())
}
