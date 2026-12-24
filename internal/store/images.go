package store

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/khushmeeet/docket/internal/api"
)

// MaxImageSize is the most bytes that one image can have.
const MaxImageSize = api.MaxImageSize

// maxImageName is in bytes. With a number before it, the name stays below the 255 bytes
// that file systems allow.
const maxImageName = 120

// imageExts are the types of image that a task can have, with their file name endings,
// the usual one first. Browsers show all of them, and coding agents can read them. SVG is
// not here, because it can hold scripts.
var imageExts = map[string][]string{
	"image/png":  {".png"},
	"image/jpeg": {".jpg", ".jpeg"},
	"image/gif":  {".gif"},
	"image/webp": {".webp"},
}

// Image is an image of a task, without its data.
type Image struct {
	ID        int64
	Name      string // a file name that fits the type, for example login.png
	Type      string // for example image/png
	Size      int    // in bytes
	CreatedAt time.Time
}

// URL is the address of the image on this server. It stays when the task moves. The time
// makes it differ from that of an earlier image with the same ID, see Server.image. Export
// makes the same address.
func (i Image) URL() string { return fmt.Sprintf("/images/%d?v=%d", i.ID, i.CreatedAt.UnixMicro()) }

// NewImage is an image file to add to a task.
type NewImage struct {
	Name string
	Data []byte
}

const imageSelect = `SELECT id, name, type, size, created_at FROM task_images WHERE task_id = $1 ORDER BY id`

// checkImage gives the type of an image, from its data and not from its name, and the
// name to keep.
func checkImage(n NewImage) (name, typ string, err error) {
	// Browsers on Windows may give a path with \.
	name = path.Base(strings.ReplaceAll(strings.ToValidUTF8(n.Name, ""), `\`, "/"))
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, name)
	if name = strings.Trim(name, " ./"); name == "" {
		name = "image"
	}
	if len(n.Data) == 0 {
		return "", "", invalid("image", "%s is empty.", name)
	}
	if len(n.Data) > MaxImageSize {
		return "", "", invalid("image", "%s is too large. An image has %d KB or less.", name, MaxImageSize>>10)
	}
	typ = http.DetectContentType(n.Data)
	exts, ok := imageExts[typ]
	if !ok {
		return "", "", invalid("image", "%s is not a PNG, JPEG, GIF or WebP image.", name)
	}
	ext := path.Ext(name)
	base := strings.TrimSuffix(name, ext)
	switch lower := strings.ToLower(ext); {
	case lower == exts[0] || len(exts) > 1 && lower == exts[1]:
	case isImageExt(lower): // a JPEG with the name x.png
		ext = exts[0]
	default:
		base, ext = name, exts[0]
	}
	for len(base)+len(ext) > maxImageName {
		_, size := utf8.DecodeLastRuneInString(base)
		base = base[:len(base)-size]
	}
	return base + ext, typ, nil
}

func isImageExt(ext string) bool {
	for _, exts := range imageExts {
		for _, e := range exts {
			if e == ext {
				return true
			}
		}
	}
	return false
}

// AddImages adds images to a task, after the ones that it has: all of them, or none if
// one is refused.
func (s *Store) AddImages(ctx context.Context, taskID int64, images []NewImage) error {
	if len(images) == 0 {
		return invalid("image", "Pick an image.")
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE tasks SET updated_at = now() WHERE id = $1`, taskID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		for _, n := range images {
			name, typ, err := checkImage(n)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO task_images (task_id, name, type, size, data) VALUES ($1, $2, $3, $4, $5)`,
				taskID, name, typ, len(n.Data), n.Data); err != nil {
				return err
			}
		}
		return nil
	})
}

// RemoveImage deletes one image of a task. It cannot be put back.
func (s *Store) RemoveImage(ctx context.Context, taskID, imageID int64) error {
	return s.exec(ctx, `DELETE FROM task_images WHERE id = $2 AND task_id = $1`, taskID, imageID)
}

// ImageData gives an image with its data.
func (s *Store) ImageData(ctx context.Context, id int64) (Image, []byte, error) {
	i := Image{ID: id}
	var data []byte
	err := s.pool.QueryRow(ctx, `SELECT name, type, size, created_at, data FROM task_images WHERE id = $1`, id).
		Scan(&i.Name, &i.Type, &i.Size, &i.CreatedAt, &data)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	return i, data, err
}
