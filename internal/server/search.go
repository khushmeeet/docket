package server

import (
	"bytes"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strings"

	"github.com/khushmeeet/docket/internal/quick"
	"github.com/khushmeeet/docket/internal/store"
)

// searchLimit is the number of results that the Search screen shows at most.
const searchLimit = 200

// gotoLimit is the number of tasks that Go to in the command palette shows.
const gotoLimit = 6

type searchData struct {
	Q        string
	Status   string // "", "open" or "done"
	Archived bool   // archived tasks show
	Groups   []searchGroup
	Total    int // all the matches that show, also past the limit
	Shown    int
	InArch   int // archived matches that show
	MoreArch int // archived matches that do not show
}

type searchGroup struct {
	Label string
	Color string
	Rows  []searchRow
}

type searchRow struct {
	store.Task
	Marked  template.HTML // the title with its matches marked
	Snippet template.HTML
}

// marked escapes text from the search and puts <mark> around the parts between
// store.MarkStart and store.MarkEnd. Stray marks are dropped, so the tags always pair.
func marked(s string) template.HTML {
	var b strings.Builder
	open := false
	for {
		i := strings.IndexAny(s, store.MarkStart+store.MarkEnd)
		if i < 0 {
			break
		}
		b.WriteString(template.HTMLEscapeString(s[:i]))
		switch {
		case s[i:i+1] == store.MarkStart && !open:
			b.WriteString("<mark>")
			open = true
		case s[i:i+1] == store.MarkEnd && open:
			b.WriteString("</mark>")
			open = false
		}
		s = s[i+1:]
	}
	b.WriteString(template.HTMLEscapeString(s))
	if open {
		b.WriteString("</mark>")
	}
	return template.HTML(b.String()) //nolint:gosec // all text is escaped above
}

// searchURL is the address of the Search screen with these settings.
func searchURL(q, status string, archived bool) string {
	v := url.Values{}
	if q != "" {
		v.Set("q", q)
	}
	if status != "" {
		v.Set("status", status)
	}
	if archived {
		v.Set("archived", "1")
	}
	if len(v) == 0 {
		return "/search"
	}
	return "/search?" + v.Encode()
}

// searchPage finds tasks by the words in their titles and descriptions. The results
// are in groups, one for each project in the order of the sidebar; archived projects
// come last.
func (s *Server) searchPage(w http.ResponseWriter, r *http.Request) {
	p, err := s.newPage(r, "Search", "search")
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	q := r.URL.Query()
	d := searchData{Q: strings.TrimSpace(q.Get("q")), Status: q.Get("status"), Archived: q.Get("archived") == "1"}
	if d.Status != "open" && d.Status != "done" {
		d.Status = ""
	}
	if d.Q != "" {
		p.Title = d.Q + " · Search"
	}
	res, err := s.store.Search(r.Context(), store.SearchQuery{Text: d.Q, Status: d.Status, Archived: d.Archived, Limit: searchLimit})
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	d.Total, d.Shown, d.MoreArch = res.Total, len(res.Hits), res.Archived

	// The hits come with the best first; the groups follow the sidebar, and in each group
	// open tasks come first, which the order of the hits already gives.
	byProject := map[int64][]searchRow{}
	for _, h := range res.Hits {
		byProject[h.ProjectID] = append(byProject[h.ProjectID], searchRow{Task: h.Task, Marked: marked(h.Title), Snippet: marked(h.Snippet)})
		if h.Archived() || h.ProjectArchived {
			d.InArch++
		}
	}
	for _, last := range []bool{false, true} {
		for _, pr := range p.AllProjects {
			if rows := byProject[pr.ID]; len(rows) > 0 && pr.Archived() == last {
				label := pr.Name
				if last {
					label += " (archived)"
				}
				d.Groups = append(d.Groups, searchGroup{Label: label, Color: pr.Color, Rows: rows})
			}
		}
	}
	if !s.openInPlace(w, r, p) {
		return
	}
	p.Data = d
	s.render(w, http.StatusOK, "search", p)
}

// gotoTasks gives the tasks for Go to in the command palette, as options for its list.
// project limits them to one project: the palette sends it when the line starts with a key.
func (s *Server) gotoTasks(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	sq := store.SearchQuery{Text: q, Limit: gotoLimit}
	if key := r.URL.Query().Get("project"); key != "" {
		pr, err := s.store.ProjectByKey(ctx, key)
		if errors.Is(err, store.ErrNotFound) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			return // no such project: no tasks
		}
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		sq.ProjectID = pr.ID
	}
	res, err := s.store.Search(ctx, sq)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	rows := make([]searchRow, len(res.Hits))
	for i, h := range res.Hits {
		rows[i] = searchRow{Task: h.Task, Marked: marked(h.Title)}
	}
	var buf bytes.Buffer
	if err := s.fragments.ExecuteTemplate(&buf, "goto", rows); err != nil {
		s.serverError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = buf.WriteTo(w)
}

// quickTask reads a quick-add line. The first word picks the project when it is a key,
// archived or not, so that a task for an archived project is refused rather than put
// in a different one. Without a key, the task goes into fallback.
func (s *Server) quickTask(r *http.Request, line, fallback string) (key string, t quick.Task, err error) {
	all, err := s.store.AllProjects(r.Context())
	if err != nil {
		return "", t, err
	}
	keys := map[string]bool{}
	for _, p := range all {
		keys[p.Key] = true
	}
	t = quick.Parse(line, func(k string) bool { return keys[k] })
	if t.Key != "" {
		return t.Key, t, nil
	}
	return fallback, t, nil
}
