package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/khushmeeet/docket/internal/store"
)

type nowData struct {
	Doing   []store.Task
	Flagged []store.Task
}

func (s *Server) nowPage(w http.ResponseWriter, r *http.Request) {
	p, err := s.newPage(r, "Now", "now")
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	doing, flagged, err := s.store.Now(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	p.Data = nowData{Doing: doing, Flagged: flagged}
	s.render(w, http.StatusOK, "now", p)
}

type taskGroup struct {
	Label string
	Color string
	Tasks []store.Task
}

func (s *Server) inboxPage(w http.ResponseWriter, r *http.Request) {
	p, err := s.newPage(r, "Inbox", "inbox")
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	tasks, err := s.store.Inbox(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	// The tasks come in the order of the sidebar, so a group starts where the project changes.
	// Names need not be unique, so the ID says where; the name is only the label.
	var groups []taskGroup
	var last int64
	for _, t := range tasks {
		if len(groups) == 0 || t.ProjectID != last {
			groups = append(groups, taskGroup{Label: t.ProjectName, Color: t.ProjectColor})
			last = t.ProjectID
		}
		groups[len(groups)-1].Tasks = append(groups[len(groups)-1].Tasks, t)
	}
	p.Data = groups
	s.render(w, http.StatusOK, "inbox", p)
}

type archiveData struct {
	Projects []store.Project
	Months   []taskGroup
}

func (s *Server) archivePage(w http.ResponseWriter, r *http.Request) {
	p, err := s.newPage(r, "Archive", "archive")
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	projects, err := s.store.ArchivedProjects(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	tasks, err := s.store.ArchivedTasks(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	var months []taskGroup
	for _, t := range tasks {
		label := t.ArchivedAt.Local().Format("January 2006")
		if len(months) == 0 || months[len(months)-1].Label != label {
			months = append(months, taskGroup{Label: label})
		}
		months[len(months)-1].Tasks = append(months[len(months)-1].Tasks, t)
	}
	p.Data = archiveData{Projects: projects, Months: months}
	s.render(w, http.StatusOK, "archive", p)
}

type statusGroup struct {
	Status store.Status
	Tasks  []store.Task
}

type projectData struct {
	Project  store.Project
	Groups   []statusGroup // Inbox, Doing, To do, and Done when ShowDone
	ShowDone bool
	Panel    *store.Task
	Edit     bool
	Selected string // the task ID of the selected row
}

// projectPage is the project list. With a task number in the path, the task panel is open.
func (s *Server) projectPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	project, err := s.store.ProjectByKey(ctx, r.PathValue("key"))
	if errors.Is(err, store.ErrNotFound) {
		s.notFound(w, r)
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if project.Key != r.PathValue("key") {
		// Keys are in capitals: /p/nl goes to /p/NL.
		to := "/p/" + project.Key
		if seq := r.PathValue("seq"); seq != "" {
			to += "/" + seq
		}
		if r.URL.RawQuery != "" {
			to += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, to, http.StatusMovedPermanently)
		return
	}

	p, err := s.newPage(r, project.Name, project.Key)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if !project.Archived() {
		p.EditProject = &project
	}
	d := projectData{Project: project, ShowDone: r.URL.Query().Get("done") == "1"}

	if seq := r.PathValue("seq"); seq != "" {
		n, err := strconv.Atoi(seq)
		if err != nil {
			s.notFound(w, r)
			return
		}
		t, err := s.store.GetTask(ctx, store.Task{ProjectKey: project.Key, Seq: n}.Ref())
		if errors.Is(err, store.ErrNotFound) {
			s.notFound(w, r)
			return
		}
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		d.Panel = &t
		d.Edit = r.URL.Query().Get("edit") == "1"
		d.Selected = t.Ref()
		p.Title = t.Ref() + " " + t.Title
	}

	tasks, err := s.store.ProjectTasks(ctx, project.ID, d.ShowDone)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	order := []store.Status{store.StatusInbox, store.StatusDoing, store.StatusTodo, store.StatusDone}
	byStatus := map[store.Status][]store.Task{}
	for _, t := range tasks {
		byStatus[t.Status] = append(byStatus[t.Status], t)
	}
	for _, st := range order {
		if len(byStatus[st]) > 0 {
			d.Groups = append(d.Groups, statusGroup{Status: st, Tasks: byStatus[st]})
		}
	}
	p.Data = d
	s.render(w, http.StatusOK, "project", p)
}

// export gives all data as one JSON file.
func (s *Server) export(w http.ResponseWriter, r *http.Request) {
	out, err := s.store.Export(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	name := "docket-" + time.Now().Format("2006-01-02") + ".json"
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(out)
}
