package server

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/khushmeeet/docket/internal/store"
)

// Each action is a plain form post that ends in a redirect, so it works without
// JavaScript. docket.js sends the same forms with fetch and swaps in the page
// that the redirect gives.

func (s *Server) createProject(w http.ResponseWriter, r *http.Request) {
	p, err := s.store.CreateProject(r.Context(), r.FormValue("name"), r.FormValue("key"), r.FormValue("color"))
	var v *store.ValidationError
	if errors.As(err, &v) {
		s.reopenDialog(w, r, "new-project", err, "name", "key", "color")
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	// Step 3 of the release plan opens the Notes page here.
	redirect(w, r, "/p/"+p.Key)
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
	default:
		s.notFound(w, r)
	}
}

func (s *Server) createTask(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	project, err := s.store.ProjectByKey(ctx, r.FormValue("project"))
	if errors.Is(err, store.ErrNotFound) {
		s.reopenDialog(w, r, "new-task", &store.ValidationError{Field: "project", Msg: "Pick a project."}, "title", "type", "project")
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	_, err = s.store.CreateTask(ctx, project.ID, r.FormValue("title"), store.Type(r.FormValue("type")))
	var v *store.ValidationError
	if errors.As(err, &v) {
		s.reopenDialog(w, r, "new-task", err, "title", "type", "project")
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	redirect(w, r, back(r))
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
		err = s.store.UpdateTask(ctx, task.ID, r.FormValue("title"), r.FormValue("body"), steps)
		var v *store.ValidationError
		if errors.As(err, &v) {
			// Stay in edit mode. The browser keeps the typed text when JavaScript sends the form.
			http.Error(w, v.Msg, http.StatusUnprocessableEntity)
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
