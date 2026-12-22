package server

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/khushmeeet/docket/internal/quick"
	"github.com/khushmeeet/docket/internal/store"
)

// Each action is a plain form post that ends in a redirect, so it works without
// JavaScript. docket.js sends the same forms with fetch and swaps in the page
// that the redirect gives.

// createProject makes a project from the New project dialog, or from the command
// palette, which docket.js sends with palette=1 and no color: the project then gets the
// next free color, and a refused project has the reason as the answer.
func (s *Server) createProject(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	color := r.FormValue("color")
	fromPalette := r.FormValue("palette") == "1"
	if fromPalette && color == "" {
		var err error
		if color, err = s.store.NextColor(ctx); err != nil {
			s.serverError(w, r, err)
			return
		}
	}
	p, err := s.store.CreateProject(ctx, r.FormValue("name"), r.FormValue("key"), color)
	var v *store.ValidationError
	if errors.As(err, &v) {
		if fromPalette {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		s.reopenDialog(w, r, "new-project", err, "name", "key", "color")
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	redirect(w, r, "/p/"+p.Key+"/notes")
}

func (s *Server) projectAction(w http.ResponseWriter, r *http.Request) {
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
	switch r.PathValue("action") {
	case "edit":
		updated, err := s.store.UpdateProject(ctx, project.ID, r.FormValue("name"), r.FormValue("key"), r.FormValue("color"))
		var v *store.ValidationError
		if errors.As(err, &v) {
			s.reopenDialog(w, r, "edit-project", err, "name", "key", "color")
			return
		}
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		// Back to the view that the dialog opened on, list or board, with the key as it is now.
		to, old := back(r), "/p/"+project.Key
		if rest, ok := strings.CutPrefix(to, old); ok && (rest == "" || rest[0] == '/' || rest[0] == '?') {
			to = "/p/" + updated.Key + rest
		} else {
			to = "/p/" + updated.Key
		}
		redirect(w, r, to)
	case "archive":
		if err := s.store.ArchiveProject(ctx, project.ID); err != nil {
			s.serverError(w, r, err)
			return
		}
		redirect(w, r, "/archive")
	case "restore":
		if err := s.store.RestoreProject(ctx, project.ID); err != nil {
			s.serverError(w, r, err)
			return
		}
		redirect(w, r, back(r))
	case "notes":
		// Save the notes. With make_line, also make a task from that line, and stay in edit mode.
		version, _ := strconv.ParseInt(r.FormValue("version"), 10, 64)
		makeLine, _ := strconv.Atoi(r.FormValue("make_line"))
		_, err := s.store.SaveNotes(ctx, project.ID, r.FormValue("body"), version, makeLine)
		if s.notesError(w, r, err) {
			return
		}
		to := "/p/" + project.Key + "/notes"
		if makeLine > 0 {
			to += "?edit=1"
		}
		redirect(w, r, to)
	case "make-task":
		line, err := strconv.Atoi(r.FormValue("line"))
		if err != nil {
			http.Error(w, "Pick a line of the notes.", http.StatusBadRequest)
			return
		}
		version, _ := strconv.ParseInt(r.FormValue("version"), 10, 64)
		_, err = s.store.MakeTask(ctx, project.ID, line, version)
		if s.notesError(w, r, err) {
			return
		}
		redirect(w, r, back(r))
	default:
		s.notFound(w, r)
	}
}

// notesError answers a change to the notes that failed, and gives true if it did.
// The page stays as it is, with the text that the user typed: docket.js shows the message.
func (s *Server) notesError(w http.ResponseWriter, r *http.Request, err error) bool {
	var v *store.ValidationError
	switch {
	case err == nil:
		return false
	case errors.As(err, &v):
		http.Error(w, v.Msg, http.StatusUnprocessableEntity)
	case errors.Is(err, store.ErrNotesChanged):
		http.Error(w, err.Error(), http.StatusConflict)
	case errors.Is(err, store.ErrNotFound):
		s.notFound(w, r)
	default:
		s.serverError(w, r, err)
	}
	return true
}

// createTask makes a task from the New task dialog, or from a quick-add line of the
// command palette: "quick" is the line, and "project" the key for a line without one.
// The page that the user was on comes back, with a note that names the new task.
func (s *Server) createTask(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	line := r.FormValue("quick") // parses the form, so r.Form is filled
	isQuick := r.Form.Has("quick")
	key, title, typ := r.FormValue("project"), r.FormValue("title"), store.Type(r.FormValue("type"))
	if isQuick {
		var t quick.Task
		var err error
		if key, t, err = s.quickTask(r, line, key); err != nil {
			s.serverError(w, r, err)
			return
		}
		title, typ = t.Title, store.Type(t.Type)
	}
	// refuse answers a refused task: the dialog opens again with the reason, or for the
	// palette, which docket.js sends, the reason is the answer.
	refuse := func(err error) {
		if isQuick {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		s.reopenDialog(w, r, "new-task", err, "title", "type", "project")
	}
	project, err := s.store.ProjectByKey(ctx, key)
	if errors.Is(err, store.ErrNotFound) {
		refuse(&store.ValidationError{Field: "project", Msg: "Pick a project."})
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if project.Archived() {
		refuse(&store.ValidationError{Field: "project", Msg: project.Name + " is archived. Restore it to add tasks."})
		return
	}
	task, err := s.store.CreateTask(ctx, project.ID, title, typ)
	var v *store.ValidationError
	if errors.As(err, &v) {
		refuse(err)
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	redirect(w, r, s.withNote(back(r), "made", task.Ref()))
}

// movedTo gives the address to go back to after a task moved from the ID old to the ID
// now. The page of the open task, on the list or the board, becomes the same page in
// the new project. A screen with the task open in place keeps it open; any other page stays.
func movedTo(to, old, now string) string {
	oldKey, oldSeq, _ := store.ParseRef(old)
	key, seq, _ := store.ParseRef(now)
	u, _ := url.Parse(to)
	for _, screen := range []string{"", "/board"} {
		if u.Path == fmt.Sprintf("/p/%s%s/%d", oldKey, screen, oldSeq) {
			u.Path = fmt.Sprintf("/p/%s%s/%d", key, screen, seq)
			return u.RequestURI()
		}
	}
	if q := u.Query(); strings.EqualFold(q.Get("task"), old) {
		q.Set("task", now)
		u.RawQuery = q.Encode()
		return u.RequestURI()
	}
	return to
}

// withNote gives the address to, with a note about a task for the foot of the page:
// "made" and the ID of a new task, or "moved" and the new ID of a moved one.
func (s *Server) withNote(to, kind, ref string) string {
	u, _ := url.Parse(to)
	q := u.Query()
	q.Set(kind, ref)
	q.Set("sig", s.sign(ref, kind))
	u.RawQuery = q.Encode()
	return u.RequestURI()
}

func (s *Server) taskAction(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	task, err := s.store.GetTask(ctx, r.PathValue("ref"))
	if errors.Is(err, store.ErrNotFound) {
		s.notFound(w, r)
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	to := back(r)
	switch r.PathValue("action") {
	case "status":
		err = s.store.SetStatus(ctx, task.ID, store.Status(r.FormValue("status")))
	case "type":
		err = s.store.SetType(ctx, task.ID, store.Type(r.FormValue("type")))
	case "project":
		var project store.Project
		project, err = s.store.ProjectByKey(ctx, r.FormValue("project"))
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, "Pick a project.", http.StatusBadRequest)
			return
		}
		if err == nil && project.ID != task.ProjectID {
			var ref string
			if ref, err = s.store.MoveTask(ctx, task.ID, project.ID); err == nil {
				to = s.withNote(movedTo(to, task.Ref(), ref), "moved", ref)
			}
		}
	case "flag":
		err = s.store.SetFlag(ctx, task.ID, r.FormValue("flagged") == "true")
	case "archive":
		err = s.store.ArchiveTask(ctx, task.ID)
	case "restore":
		err = s.store.RestoreTask(ctx, task.ID)
	case "check":
		var item int64
		item, err = strconv.ParseInt(r.FormValue("item"), 10, 64)
		if err != nil {
			http.Error(w, "Bad checklist step", http.StatusBadRequest)
			return
		}
		err = s.store.SetCheck(ctx, task.ID, item, r.FormValue("done") == "true")
	case "edit":
		if err := r.ParseForm(); err != nil {
			http.Error(w, "Bad form", http.StatusBadRequest)
			return
		}
		ids, texts := r.PostForm["step_id"], r.PostForm["step_text"]
		if len(ids) != len(texts) {
			http.Error(w, "Bad checklist", http.StatusBadRequest)
			return
		}
		steps := make([]store.Step, len(texts))
		for i := range texts {
			id, _ := strconv.ParseInt(ids[i], 10, 64)
			steps[i] = store.Step{ID: id, Text: texts[i]}
		}
		err = s.store.UpdateTask(ctx, task.ID, r.FormValue("version"), r.FormValue("title"), r.FormValue("body"), steps)
		var v *store.ValidationError
		if errors.As(err, &v) {
			// Stay in edit mode. The browser keeps the typed text when JavaScript sends the form.
			http.Error(w, v.Msg, http.StatusUnprocessableEntity)
			return
		}
		if errors.Is(err, store.ErrTaskChanged) {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
	default:
		s.notFound(w, r)
		return
	}
	var v *store.ValidationError
	if errors.As(err, &v) {
		http.Error(w, v.Msg, http.StatusBadRequest)
		return
	}
	if errors.Is(err, store.ErrNotFound) {
		s.notFound(w, r)
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	redirect(w, r, to)
}
