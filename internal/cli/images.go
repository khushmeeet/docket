package cli

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/khushmeeet/docket/internal/api"
)

// savedImage is an image that "dk image get" wrote to a file.
type savedImage struct {
	Number int    `json:"number"`
	Name   string `json:"name"`
	Type   string `json:"type"`
	Path   string `json:"path"`
}

func imageGet(fs *flag.FlagSet) func(*app, []string) error {
	dir := fs.String("dir", "", "save the files in `DIR` (default: a new temporary directory)")
	return func(a *app, args []string) error {
		if err := needs(args, 1, 0); err != nil {
			return err
		}
		numbers, err := numbersOf(args[1:])
		if err != nil {
			return err
		}
		var t api.TaskDetail
		if err := a.get(path("tasks", args[0]), &t); err != nil {
			return err
		}
		if len(numbers) == 0 {
			for n := range t.Images {
				numbers = append(numbers, n+1)
			}
		}
		for _, n := range numbers {
			if n > len(t.Images) {
				return &apiError{http.StatusNotFound, fmt.Sprintf("%s has no image %d. It has %d images.", t.ID, n, len(t.Images))}
			}
		}
		saved := []savedImage{}
		if len(numbers) > 0 {
			if *dir == "" {
				*dir, err = os.MkdirTemp("", "docket-"+t.ID+"-")
			} else if err = os.MkdirAll(*dir, 0o755); err == nil {
				*dir, err = filepath.Abs(*dir)
			}
			if err != nil {
				return err
			}
		}
		for _, n := range numbers {
			i := t.Images[n-1]
			// The number keeps apart images with one name, such as pasted ones. The name
			// comes from the server, so it must not lead out of the directory.
			name := fmt.Sprintf("%d-%s", n, strings.NewReplacer("/", "_", `\`, "_").Replace(i.Name))
			file := filepath.Join(*dir, name)
			if err := a.saveImage(i, file); err != nil {
				return err
			}
			saved = append(saved, savedImage{Number: n, Name: i.Name, Type: i.Type, Path: file})
		}
		return a.print(saved, func() {
			if len(saved) == 0 {
				fmt.Fprintf(a.Stdout, "%s has no images.\n", t.ID)
			}
			for _, s := range saved {
				fmt.Fprintln(a.Stdout, s.Path)
			}
		})
	}
}

// saveImage writes the data of an image to a new file. It does not write over a file.
func (a *app) saveImage(i api.Image, file string) error {
	res, err := a.api.forImages().sendBody(a.ctx, http.MethodGet, i.URL, "", nil, "image/")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, res.Body)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(file) // a part of an image is of no use
	}
	return err
}

// maxImageSource is the most bytes of a file that dk reads to shrink it.
const maxImageSource = 100 << 20

func imageAdd(a *app, args []string) error {
	if err := needs(args, 2, 0); err != nil {
		return err
	}
	// Read all the files first, so that a wrong name adds nothing.
	files := make([][]byte, len(args)-1)
	for n, name := range args[1:] {
		info, err := os.Stat(name)
		if err != nil {
			return err
		}
		tooLarge := &apiError{http.StatusRequestEntityTooLarge,
			fmt.Sprintf("%s is too large, and dk cannot shrink it. An image has %d KB or less. Nothing is added.", name, api.MaxImageSize>>10)}
		if info.Size() > maxImageSource {
			return tooLarge
		}
		if files[n], err = os.ReadFile(name); err != nil {
			return err
		}
		if was := len(files[n]); was > api.MaxImageSize {
			if files[n], err = shrinkImage(files[n], api.MaxImageSize); err != nil {
				return tooLarge
			}
			fmt.Fprintf(a.Stderr, "dk: %s has %s, so dk shrinks it to %s.\n", name, fileSize(was), fileSize(len(files[n])))
		}
	}
	var t api.TaskDetail
	var failed error
	added := 0
	ref := args[0]
	for n, data := range files {
		q := url.Values{"name": {filepath.Base(args[n+1])}}
		if failed = a.api.upload(a.ctx, path("tasks", ref, "images")+"?"+q.Encode(), bytes.NewReader(data), &t); failed != nil {
			break
		}
		added++
		ref = t.ID // a new one if the task moved
	}
	// Docket refused one: the ones before it are on the task, so show them.
	if added > 0 {
		if err := a.print(t, func() { a.printImages(t) }); err != nil {
			return err
		}
	}
	return failed
}
