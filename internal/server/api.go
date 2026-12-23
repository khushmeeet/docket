package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/khushmeeet/docket/internal/api"
	"github.com/khushmeeet/docket/internal/store"
)

// The JSON API is for the dk command. It does what the pages do, behind the same checks:
// the Host check, and no changes from other sites.

// maxAPIBody is more than the longest notes need, with each character escaped.
const maxAPIBody = 4 << 20

func (s *Server) apiRoutes(mux *http.ServeMux) {
	handleMax := func(pattern string, maxBody int64, h func(r *http.Request) (any, error)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, maxBody)
			out, err := h(r)
			if err != nil {
				s.apiError(w, r, err)
				return
			}
			writeJSON(w, http.StatusOK, out)
		})
	}
	handle := func(pattern string, h func(r *http.Request) (any, error)) { handleMax(pattern, maxAPIBody, h) }
	handle("GET /api/now", s.apiNow)
	handle("GET /api/inbox", s.apiInbox)
	handle("GET /api/archive", s.apiArchive)
	handle("GET /api/search", s.apiSearch)
	handle("GET /api/projects", s.apiProjects)
	handle("POST /api/projects", s.apiCreateProject)
	handle("GET /api/projects/{key}", s.apiProject)
	handle("PATCH /api/projects/{key}", s.apiChangeProject)
	handle("GET /api/projects/{key}/notes", s.apiNotes)
	handle("PUT /api/projects/{key}/notes", s.apiSaveNotes)
	handle("POST /api/projects/{key}/notes/tasks", s.apiMakeTasks)
	handle("GET /api/tasks", s.apiTasks)
	handle("POST /api/tasks", s.apiCreateTask)
	handle("GET /api/tasks/{ref}", s.apiTask)
	handle("PATCH /api/tasks/{ref}", s.apiChangeTask)
	handle("POST /api/tasks/{ref}/move", s.apiMoveTask)
	handleMax("POST /api/tasks/{ref}/images", store.MaxImageSize, s.apiAddImage)
	handle("/api/", func(r *http.Request) (any, error) {
		return nil, &apiFailure{http.StatusNotFound, "This Docket server has no " + r.Method + " " + r.URL.Path + "."}
	})
}

// apiFailure is an error with its HTTP status.
type apiFailure struct {
	status int
	msg    string
}

func (e *apiFailure) Error() string { return e.msg }

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func (s *Server) apiError(w http.ResponseWriter, r *http.Request, err error) {
	var v *store.ValidationError
	var f *apiFailure
	switch {
	case errors.As(err, &v):
		writeJSON(w, http.StatusUnprocessableEntity, api.Error{Error: v.Msg, Field: v.Field})
	case errors.As(err, &f):
		writeJSON(w, f.status, api.Error{Error: f.msg})
	case errors.Is(err, store.ErrNotesChanged):
		writeJSON(w, http.StatusConflict, api.Error{Error: "The notes changed after you read them. Read them again, and use the new version."})
	case errors.Is(err, store.ErrNotFound):
		writeJSON(w, http.StatusNotFound, api.Error{Error: "Not found."})
	case errors.Is(err, context.Canceled):
	default:
		s.log.Error("server error", "method", r.Method, "path", r.URL.Path, "error", err)
		writeJSON(w, http.StatusInternalServerError, api.Error{Error: "Internal server error"})
	}
}

// readJSON reads the request. It refuses a part that it does not know, so that a
// spelling error does not look like a change that worked.
func readJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			return &apiFailure{http.StatusRequestEntityTooLarge, "The request is too large."}
		}
		return &apiFailure{http.StatusBadRequest, "Bad JSON: " + err.Error()}
	}
	return nil
}

func (s *Server) projectFor(ctx context.Context, key string) (store.Project, error) {
	p, err := s.store.ProjectByKey(ctx, key)
	if errors.Is(err, store.ErrNotFound) {
		return p, &apiFailure{http.StatusNotFound, "No project has the key " + strconv.Quote(key) + "."}
	}
	return p, err
}

func (s *Server) taskFor(ctx context.Context, ref string) (store.Task, error) {
	t, err := s.store.GetTask(ctx, ref)
	if errors.Is(err, store.ErrNotFound) {
		return t, &apiFailure{http.StatusNotFound, "No task has the ID " + strconv.Quote(ref) + ". A task that moved to a different project has a new ID."}
	}
	return t, err
}

func apiProject(p store.Project) api.Project {
	return api.Project{Key: p.Key, Name: p.Name, Color: p.Color, Open: p.Open, Done: p.Done, ArchivedAt: p.ArchivedAt}
}

func apiProjects(ps []store.Project) []api.Project {
	out := make([]api.Project, len(ps))
	for i, p := range ps {
		out[i] = apiProject(p)
	}
	return out
}

func apiTask(t store.Task) api.Task {
	return api.Task{ID: t.Ref(), Project: t.ProjectKey, Title: t.Title, Type: string(t.Type), Status: string(t.Status),
		Flagged: t.Flagged, StepsDone: t.ChecksDone, StepsTotal: t.ChecksTotal, CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt,
		DoneAt: t.DoneAt, ArchivedAt: t.ArchivedAt, ProjectArchived: t.ProjectArchived}
}

func apiTasks(ts []store.Task) []api.Task {
	out := make([]api.Task, len(ts))
	for i, t := range ts {
		out[i] = apiTask(t)
	}
	return out
}

func apiDetail(t store.Task) api.TaskDetail {
	d := api.TaskDetail{Task: apiTask(t), Body: t.Body, Checklist: make([]api.Step, len(t.Checklist)), Images: apiImages(t.Images)}
	for i, c := range t.Checklist {
		d.Checklist[i] = api.Step{ID: c.ID, Text: c.Text, Done: c.Done}
	}
	return d
}

func (s *Server) apiNow(r *http.Request) (any, error) {
	doing, flagged, err := s.store.Now(r.Context())
	return api.Now{Doing: apiTasks(doing), Flagged: apiTasks(flagged)}, err
}

func (s *Server) apiInbox(r *http.Request) (any, error) {
	tasks, err := s.store.Inbox(r.Context())
	return api.Tasks{Tasks: apiTasks(tasks)}, err
}

func (s *Server) apiArchive(r *http.Request) (any, error) {
	projects, err := s.store.ArchivedProjects(r.Context())
	if err != nil {
		return nil, err
	}
	tasks, err := s.store.ArchivedTasks(r.Context())
	return api.Archive{Projects: apiProjects(projects), Tasks: apiTasks(tasks)}, err
}

// queryProject gives the ID of the project in the query, or 0 when it has none.
func (s *Server) queryProject(ctx context.Context, q url.Values) (int64, error) {
	key := q.Get("project")
	if key == "" {
		return 0, nil
	}
	p, err := s.projectFor(ctx, key)
	return p.ID, err
}

func (s *Server) apiSearch(r *http.Request) (any, error) {
	q := r.URL.Query()
	sq := store.SearchQuery{Text: q.Get("q"), Status: q.Get("status"), Archived: q.Get("archived") == "1", Limit: searchLimit}
	if sq.Status != "" && sq.Status != "open" && sq.Status != "done" {
		return nil, &store.ValidationError{Field: "status", Msg: "Pick open or done."}
	}
	if n, err := strconv.Atoi(q.Get("limit")); err == nil && n > 0 && n < searchLimit {
		sq.Limit = n
	}
	var err error
	if sq.ProjectID, err = s.queryProject(r.Context(), q); err != nil {
		return nil, err
	}
	res, err := s.store.Search(r.Context(), sq)
	if err != nil {
		return nil, err
	}
	out := api.SearchResult{Tasks: make([]api.Hit, len(res.Hits)), Total: res.Total, ArchivedHidden: res.Archived}
	unmark := strings.NewReplacer(store.MarkStart, "", store.MarkEnd, "")
	for i, h := range res.Hits {
		out.Tasks[i] = api.Hit{Task: apiTask(h.Task), Snippet: unmark.Replace(h.Snippet)}
	}
	return out, nil
}

func (s *Server) apiProjects(r *http.Request) (any, error) {
	ps, err := s.store.Projects(r.Context())
	return api.Projects{Projects: apiProjects(ps)}, err
}

func (s *Server) apiProject(r *http.Request) (any, error) {
	p, err := s.projectFor(r.Context(), r.PathValue("key"))
	return apiProject(p), err
}

func (s *Server) apiCreateProject(r *http.Request) (any, error) {
	var in api.NewProject
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	if in.Color == "" {
		var err error
		if in.Color, err = s.store.NextColor(r.Context()); err != nil {
			return nil, err
		}
	}
	p, err := s.store.CreateProject(r.Context(), in.Name, in.Key, in.Color)
	return apiProject(p), err
}

func (s *Server) apiChangeProject(r *http.Request) (any, error) {
	ctx := r.Context()
	var in api.ProjectChange
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	p, err := s.projectFor(ctx, r.PathValue("key"))
	if err != nil {
		return nil, err
	}
	if in.Name != nil || in.Key != nil || in.Color != nil {
		name, key, color := p.Name, p.Key, p.Color
		for _, f := range []struct{ from, to *string }{{in.Name, &name}, {in.Key, &key}, {in.Color, &color}} {
			if f.from != nil {
				*f.to = *f.from
			}
		}
		if p, err = s.store.UpdateProject(ctx, p.ID, name, key, color); err != nil {
			return nil, err
		}
	}
	if in.Archived != nil {
		change := s.store.RestoreProject
		if *in.Archived {
			change = s.store.ArchiveProject
		}
		if err := change(ctx, p.ID); err != nil {
			return nil, err
		}
	}
	p, err = s.projectFor(ctx, p.Key)
	return apiProject(p), err
}

func (s *Server) apiNotes(r *http.Request) (any, error) {
	p, err := s.projectFor(r.Context(), r.PathValue("key"))
	if err != nil {
		return nil, err
	}
	n, err := s.store.Notes(r.Context(), p.ID)
	return api.Notes{Project: p.Key, Version: n.Version(), UpdatedAt: n.UpdatedAt, Body: n.Body}, err
}

// apiSaveNotes does not give the new version: a later save must start from a new read,
// because the notes can change between the save and the answer.
func (s *Server) apiSaveNotes(r *http.Request) (any, error) {
	var in api.SaveNotes
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	p, err := s.projectFor(r.Context(), r.PathValue("key"))
	if err != nil {
		return nil, err
	}
	_, err = s.store.SaveNotes(r.Context(), p.ID, in.Body, in.Version, 0)
	return struct{}{}, err
}

func (s *Server) apiMakeTasks(r *http.Request) (any, error) {
	ctx := r.Context()
	var in api.MakeTasks
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	p, err := s.projectFor(ctx, r.PathValue("key"))
	if err != nil {
		return nil, err
	}
	refs, err := s.store.MakeTasks(ctx, p.ID, in.Lines, in.Version)
	if err != nil {
		return nil, err
	}
	out := api.Tasks{Tasks: []api.Task{}}
	for _, ref := range refs {
		t, err := s.taskFor(ctx, ref)
		if err != nil {
			return nil, err
		}
		out.Tasks = append(out.Tasks, apiTask(t))
	}
	return out, nil
}

// apiTasks lists open tasks. status names other statuses, separated by commas, or "all".
func (s *Server) apiTasks(r *http.Request) (any, error) {
	q := r.URL.Query()
	f := store.TaskFilter{Type: store.Type(q.Get("type")), Flagged: q.Get("flagged") == "1"}
	switch st := q.Get("status"); st {
	case "":
		f.Statuses = []store.Status{store.StatusInbox, store.StatusTodo, store.StatusDoing}
	case "all":
	default:
		for _, one := range strings.Split(st, ",") {
			f.Statuses = append(f.Statuses, store.Status(strings.TrimSpace(one)))
		}
	}
	var err error
	if f.ProjectID, err = s.queryProject(r.Context(), q); err != nil {
		return nil, err
	}
	tasks, err := s.store.ListTasks(r.Context(), f)
	return api.Tasks{Tasks: apiTasks(tasks)}, err
}

func (s *Server) apiCreateTask(r *http.Request) (any, error) {
	var in api.NewTask
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	p, err := s.projectFor(r.Context(), in.Project)
	if err != nil {
		return nil, err
	}
	if p.Archived() {
		return nil, &store.ValidationError{Field: "project", Msg: p.Name + " is archived. Restore it to add tasks."}
	}
	t, err := s.store.AddTask(r.Context(), p.ID, store.NewTask{Title: in.Title, Type: store.Type(in.Type),
		Status: store.Status(in.Status), Flagged: in.Flagged, Body: in.Body, Steps: in.Steps})
	return apiDetail(t), err
}

func (s *Server) apiTask(r *http.Request) (any, error) {
	t, err := s.taskFor(r.Context(), r.PathValue("ref"))
	return apiDetail(t), err
}

func (s *Server) apiChangeTask(r *http.Request) (any, error) {
	ctx := r.Context()
	var in api.TaskChange
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	t, err := s.taskFor(ctx, r.PathValue("ref"))
	if err != nil {
		return nil, err
	}
	c := store.TaskChange{Title: in.Title, Type: (*store.Type)(in.Type), Status: (*store.Status)(in.Status),
		Flagged: in.Flagged, Body: in.Body, AppendBody: in.AppendBody, AddSteps: in.AddSteps}
	for _, st := range in.Steps {
		c.Steps = append(c.Steps, store.StepChange{ID: st.ID, Text: st.Text, Done: st.Done, Remove: st.Remove})
	}
	if changes(in) {
		if err := s.store.ChangeTask(ctx, t.ID, c); err != nil {
			return nil, err
		}
	}
	if in.Archived != nil {
		change := s.store.RestoreTask
		if *in.Archived {
			change = s.store.ArchiveTask
		}
		if err := change(ctx, t.ID); err != nil {
			return nil, err
		}
	}
	t, err = s.taskFor(ctx, t.Ref())
	return apiDetail(t), err
}

// changes tells whether a change has any part other than Archived.
func changes(c api.TaskChange) bool {
	return c.Title != nil || c.Type != nil || c.Status != nil || c.Flagged != nil || c.Body != nil ||
		c.AppendBody != "" || len(c.AddSteps) > 0 || len(c.Steps) > 0
}

func (s *Server) apiMoveTask(r *http.Request) (any, error) {
	ctx := r.Context()
	var in api.Move
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	t, err := s.taskFor(ctx, r.PathValue("ref"))
	if err != nil {
		return nil, err
	}
	p, err := s.projectFor(ctx, in.Project)
	if err != nil {
		return nil, err
	}
	ref := t.Ref()
	if p.ID != t.ProjectID { // a move to its own project would only use up a number
		if ref, err = s.store.MoveTask(ctx, t.ID, p.ID); err != nil {
			return nil, err
		}
	}
	t, err = s.taskFor(ctx, ref)
	return apiDetail(t), err
}
