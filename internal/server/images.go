package server

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/khushmeeet/docket/internal/api"
	"github.com/khushmeeet/docket/internal/store"
)

// maxImageForm is the most bytes that one form with images can have. The server holds
// all of them in memory while it saves them. docket.js checks it before it sends.
const maxImageForm = 4 * store.MaxImageSize

// formOverhead is room for the other parts of the form: the field names and "back".
const formOverhead = 64 << 10

// image gives the data of an image. An image never changes, so the browser keeps it.
func (s *Server) image(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "There is no such image.", http.StatusNotFound)
		return
	}
	i, data, err := s.store.ImageData(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		http.Error(w, "There is no such image.", http.StatusNotFound)
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", i.Type)
	h.Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": i.Name}))
	h.Set("Cache-Control", "private, max-age=31536000, immutable")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
}

// addImages adds the image files of a form to a task. Unlike the other changes, it can be
// large, so it limits the form before it reads it.
func (s *Server) addImages(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxImageForm+formOverhead)
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			http.Error(w, fmt.Sprintf("That is too much at once. Add %d MB or less.", maxImageForm>>20), http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "Bad form", http.StatusBadRequest)
		return
	}
	defer r.MultipartForm.RemoveAll()
	task, err := s.store.GetTask(r.Context(), r.PathValue("ref"))
	if err == nil {
		var images []store.NewImage
		for _, f := range r.MultipartForm.File["image"] {
			if f.Filename == "" && f.Size == 0 { // the form without a file
				continue
			}
			file, err := f.Open()
			if err != nil {
				s.serverError(w, r, err)
				return
			}
			data, err := io.ReadAll(file)
			file.Close()
			if err != nil {
				s.serverError(w, r, err)
				return
			}
			images = append(images, store.NewImage{Name: f.Filename, Data: data})
		}
		err = s.store.AddImages(r.Context(), task.ID, images)
	}
	s.imageDone(w, r, err)
}

func (s *Server) removeImage(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.notFound(w, r)
		return
	}
	task, err := s.store.GetTask(r.Context(), r.PathValue("ref"))
	if err == nil {
		err = s.store.RemoveImage(r.Context(), task.ID, id)
	}
	s.imageDone(w, r, err)
}

// imageDone answers a change to the images of a task.
func (s *Server) imageDone(w http.ResponseWriter, r *http.Request, err error) {
	var v *store.ValidationError
	switch {
	case err == nil:
		redirect(w, r, back(r))
	case errors.As(err, &v):
		http.Error(w, v.Msg, http.StatusUnprocessableEntity)
	case errors.Is(err, store.ErrNotFound):
		s.notFound(w, r)
	default:
		s.serverError(w, r, err)
	}
}

// apiAddImage adds the image in the body of the request, as it is. ?name= is its file name.
func (s *Server) apiAddImage(r *http.Request) (any, error) {
	ctx := r.Context()
	t, err := s.taskFor(ctx, r.PathValue("ref"))
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(r.Body)
	if err != nil {
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			return nil, &apiFailure{http.StatusRequestEntityTooLarge,
				fmt.Sprintf("The image is too large. An image has %d MB or less.", store.MaxImageSize>>20)}
		}
		return nil, err
	}
	if err := s.store.AddImages(ctx, t.ID, []store.NewImage{{Name: r.URL.Query().Get("name"), Data: data}}); err != nil {
		return nil, err
	}
	t, err = s.taskFor(ctx, t.Ref())
	return apiDetail(t), err
}

func apiImages(images []store.Image) []api.Image {
	out := make([]api.Image, len(images))
	for n, i := range images {
		out[n] = api.Image{ID: i.ID, Name: i.Name, Type: i.Type, Size: i.Size, URL: i.URL(), CreatedAt: i.CreatedAt}
	}
	return out
}
