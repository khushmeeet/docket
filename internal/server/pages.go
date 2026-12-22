package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/khushmeeet/docket/internal/notes"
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
	if !s.openInPlace(w, r, p) {
		return
	}
	p.Data = nowData{Doing: doing, Flagged: flagged}
	p.Intro = len(p.AllProjects) == 0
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
	if !s.openInPlace(w, r, p) {
		return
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
	if !s.openInPlace(w, r, p) {
		return
	}
	p.Data = archiveData{Projects: projects, Months: months}
	s.render(w, http.StatusOK, "archive", p)
}

type statusGroup struct {
	Status store.Status
	Tasks  []store.Task
}

type projectData struct {
	Head     projectHeader
	Groups   []statusGroup // Inbox, Doing, To do, and Done when ShowDone
	ShowDone bool
}

// projectHeader is the head of the project screens: the name, the counts, and the view switch.
type projectHeader struct {
	Project store.Project
	View    string // list, board or notes
}

// projectPageFor finds the project of a project screen and gives its page. It answers
// the request itself, and gives ok false, when there is no such project, or when
// the key in the path is not in capitals: /p/nl/board goes to /p/NL/board.
func (s *Server) projectPageFor(w http.ResponseWriter, r *http.Request) (store.Project, *page, bool) {
	key := r.PathValue("key")
	project, err := s.store.ProjectByKey(r.Context(), key)
	if errors.Is(err, store.ErrNotFound) {
		s.notFound(w, r)
		return project, nil, false
	}
	if err != nil {
		s.serverError(w, r, err)
		return project, nil, false
	}
	if project.Key != key {
		to := "/p/" + project.Key + strings.TrimPrefix(r.URL.Path, "/p/"+key)
		if r.URL.RawQuery != "" {
			to += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, to, http.StatusMovedPermanently)
		return project, nil, false
	}
	p, err := s.newPage(r, project.Name, project.Key)
	if err != nil {
		s.serverError(w, r, err)
		return project, nil, false
	}
	if !project.Archived() {
		p.EditProject = &project
	}
	return project, p, true
}

// taskPanel is the data of the task panel, which shows the open task at the right of a screen.
type taskPanel struct {
	Task     store.Task
	Desc     template.HTML // the description, as formatted text
	Edit     bool
	Self     string // the address of the screen with the task open
	Close    string // the address of the screen without the task
	EditLink string // the address of the screen with the task open in edit mode
}

// openFromPath opens the task panel of a project screen, for the task number in the
// path, if there is one. screen is the address of that screen without the task. It
// answers the request itself, and gives false, when the project has no such task.
func (s *Server) openFromPath(w http.ResponseWriter, r *http.Request, project store.Project, p *page, screen string) bool {
	seq := r.PathValue("seq")
	if seq == "" {
		return true
	}
	n, err := strconv.Atoi(seq)
	if err != nil {
		s.notFound(w, r)
		return false
	}
	t, err := s.store.GetTask(r.Context(), store.Task{ProjectKey: project.Key, Seq: n}.Ref())
	if errors.Is(err, store.ErrNotFound) {
		s.notFound(w, r)
		return false
	}
	if err != nil {
		s.serverError(w, r, err)
		return false
	}
	self, done := fmt.Sprintf("%s/%d", screen, t.Seq), ""
	if r.URL.Query().Get("done") == "1" {
		done = "?done=1"
	}
	return s.openPanel(w, r, p, t, self+done, screen+done)
}

// openInPlace opens the task panel of a screen that is not a list or board of one
// project, for the task in ?task=ID, if there is one. An ID with no task opens nothing:
// the task may have moved to a different project. It answers the request itself, and
// gives false, when that fails.
func (s *Server) openInPlace(w http.ResponseWriter, r *http.Request, p *page) bool {
	p.InPlace = true
	ref := r.URL.Query().Get("task")
	if ref == "" {
		return true
	}
	t, err := s.store.GetTask(r.Context(), ref)
	if errors.Is(err, store.ErrNotFound) {
		return true
	}
	if err != nil {
		s.serverError(w, r, err)
		return false
	}
	return s.openPanel(w, r, p, t, withTask(p.Screen, t.Ref()), p.Screen)
}

// openPanel puts a task in the task panel of a page, and its ID and title in the page
// title. It answers the request itself, and gives false, when that fails.
func (s *Server) openPanel(w http.ResponseWriter, r *http.Request, p *page, t store.Task, self, closed string) bool {
	src := []byte(t.Body)
	root := notes.ParseDescription(src)
	refs, err := s.store.NoteRefs(r.Context(), notes.Refs(root))
	if err != nil {
		s.serverError(w, r, err)
		return false
	}
	desc, err := renderDescription(src, root, refs, p.TaskLink)
	if err != nil {
		s.serverError(w, r, err)
		return false
	}
	path, query, more := strings.Cut(self, "?")
	edit := path + "?edit=1"
	if more {
		edit += "&" + query
	}
	p.Title = t.Ref() + " " + t.Title
	p.Panel = &taskPanel{Task: t, Desc: desc, Edit: r.URL.Query().Get("edit") == "1", Self: self, Close: closed, EditLink: edit}
	return true
}

// projectPage is the project list. With a task number in the path, the task panel is open.
func (s *Server) projectPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	project, p, ok := s.projectPageFor(w, r)
	if !ok {
		return
	}
	d := projectData{Head: projectHeader{Project: project, View: "list"}, ShowDone: r.URL.Query().Get("done") == "1"}
	if !s.openFromPath(w, r, project, p, "/p/"+project.Key) {
		return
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

// boardDone is the number of done tasks that the Done column shows, until the user asks for all.
const boardDone = 3

type boardColumn struct {
	Status  store.Status
	Count   int          // all the tasks with the status, also those that do not show
	Tasks   []store.Task // the cards
	Earlier int          // the done tasks that do not show
	Fewer   bool         // all done tasks show, and a link can show only the recent ones
}

type boardData struct {
	Head    projectHeader
	Columns []boardColumn
	AllDone bool
}

// boardPage shows the tasks of one project in four columns, one for each status.
// The Done column shows the most recently done tasks, and the number of earlier ones.
// With a task number in the path, the task panel is open at the right of the board.
func (s *Server) boardPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	project, p, ok := s.projectPageFor(w, r)
	if !ok {
		return
	}
	p.Title = project.Name + " board"
	d := boardData{Head: projectHeader{Project: project, View: "board"}, AllDone: r.URL.Query().Get("done") == "1"}
	if !s.openFromPath(w, r, project, p, "/p/"+project.Key+"/board") {
		return
	}

	open, err := s.store.ProjectTasks(ctx, project.ID, false)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	limit := boardDone
	if d.AllDone {
		limit = 0
	}
	done, err := s.store.DoneTasks(ctx, project.ID, limit)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	byStatus := map[store.Status][]store.Task{store.StatusDone: done}
	for _, t := range open {
		byStatus[t.Status] = append(byStatus[t.Status], t)
	}
	for _, st := range store.Statuses {
		col := boardColumn{Status: st, Tasks: byStatus[st], Count: len(byStatus[st])}
		if st == store.StatusDone {
			col.Count = project.Done
			col.Earlier = max(0, project.Done-len(done))
			col.Fewer = d.AllDone && project.Done > boardDone
		}
		d.Columns = append(d.Columns, col)
	}
	p.Data = d
	s.render(w, http.StatusOK, "board", p)
}

type notesData struct {
	Head     projectHeader
	HTML     template.HTML // the notes as formatted text
	Body     string        // the Markdown, for edit mode
	Version  int64         // sent back with a change, so a change from an old page is refused
	Edit     bool
	Editable bool // the project is not archived
	Rows     int  // the height of the text box in edit mode
}

// notesPage shows the Notes page of a project as formatted text, or with ?edit=1 its
// Markdown in a text box. An archived project's notes can be read, not changed. With
// ?task=ID, the task panel is open next to the notes, and ?edit=1 is for that task.
func (s *Server) notesPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	project, p, ok := s.projectPageFor(w, r)
	if !ok {
		return
	}
	p.Title = project.Name + " notes"
	n, err := s.store.Notes(ctx, project.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	d := notesData{
		Head: projectHeader{Project: project, View: "notes"},
		Body: n.Body, Version: n.Version(), Editable: !project.Archived(),
	}
	if !s.openInPlace(w, r, p) {
		return
	}
	d.Edit = d.Editable && p.Panel == nil && r.URL.Query().Get("edit") == "1"
	if d.Edit {
		d.Rows = max(16, strings.Count(n.Body, "\n")+4)
	} else if n.Body != "" {
		src := []byte(n.Body)
		root := notes.Parse(src)
		refs, err := s.store.NoteRefs(ctx, notes.Refs(root))
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		if d.HTML, err = renderNotes(src, root, refs, p.TaskLink, d.Editable); err != nil {
			s.serverError(w, r, err)
			return
		}
	}
	p.Data = d
	s.render(w, http.StatusOK, "notes", p)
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
