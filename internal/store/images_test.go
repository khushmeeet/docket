package store

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

const (
	pngHead  = "\x89PNG\r\n\x1a\n"
	jpegHead = "\xff\xd8\xff\xe0"
	webpHead = "RIFF\x10\x00\x00\x00WEBPVP8 "
)

func TestCheckImage(t *testing.T) {
	long := strings.Repeat("é", 200)
	for _, c := range []struct{ name, data, want, typ string }{
		{"login.png", pngHead, "login.png", "image/png"},
		{"Photo.JPEG", jpegHead, "Photo.JPEG", "image/jpeg"},
		{"photo.png", jpegHead, "photo.jpg", "image/jpeg"}, // the data says the type
		{"run.sh", pngHead, "run.sh.png", "image/png"},
		{"v1.2 menu", webpHead, "v1.2 menu.webp", "image/webp"},
		{"../../etc/x.gif", "GIF89a", "x.gif", "image/gif"},
		{`C:\pics\x.gif`, "GIF89a", "x.gif", "image/gif"},
		{"a\nb\x00.png", pngHead, "ab.png", "image/png"},
		{"", pngHead, "image.png", "image/png"},
		{"..", pngHead, "image.png", "image/png"},
		{long + ".png", pngHead, long[:116] + ".png", "image/png"},
	} {
		name, typ, err := checkImage(NewImage{c.name, []byte(c.data)})
		if err != nil || name != c.want || typ != c.typ {
			t.Errorf("%q: got %q %q %v, want %q %q", c.name, name, typ, err, c.want, c.typ)
		}
	}
	for _, data := range []string{"", "text", "<svg xmlns='http://www.w3.org/2000/svg'/>", pngHead + strings.Repeat("x", MaxImageSize)} {
		var v *ValidationError
		if _, _, err := checkImage(NewImage{"x.png", []byte(data)}); !errors.As(err, &v) {
			t.Errorf("data of %d bytes: got %v, want a refusal", len(data), err)
		}
	}
}

func TestImages(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	nl, hr := mustProject(t, s, "Nightlight", "NL"), mustProject(t, s, "Harbor", "HR")
	task, other := mustTask(t, s, nl, "one"), mustTask(t, s, nl, "two")
	version := task.EditVersion()

	one, two := NewImage{"a.png", []byte(pngHead + "a")}, NewImage{"b.jpg", []byte(jpegHead + "b")}
	if err := s.AddImages(ctx, task.ID, []NewImage{one, two}); err != nil {
		t.Fatal(err)
	}
	// One refused image: none is added.
	if err := s.AddImages(ctx, task.ID, []NewImage{one, {"x.png", []byte("text")}}); err == nil {
		t.Fatal("text was taken as an image")
	}
	if err := s.AddImages(ctx, 999, []NewImage{one}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("no such task: %v", err)
	}
	got, err := s.GetTask(ctx, "NL-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Images) != 2 || got.Images[0].Name != "a.png" || got.Images[1].Type != "image/jpeg" || got.Images[1].Size != 5 {
		t.Fatalf("images %+v", got.Images)
	}
	if got.EditVersion() != version {
		t.Error("an image changed the edit version, so a save in edit mode would be refused")
	}

	// The images move with the task, at the same address.
	id := got.Images[0].ID
	if _, err := s.MoveTask(ctx, task.ID, hr.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.GetTask(ctx, "HR-1"); len(got.Images) != 2 || got.Images[0].ID != id {
		t.Fatalf("after the move: %+v", got.Images)
	}
	i, data, err := s.ImageData(ctx, id)
	if err != nil || i.Name != "a.png" || !bytes.Equal(data, one.Data) {
		t.Fatalf("data %q of %+v: %v", data, i, err)
	}

	out, err := s.Export(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range out.Tasks {
		if e.ID == "HR-1" && (len(e.Images) != 2 || e.Images[0].URL != got.Images[0].URL() || !e.Images[0].CreatedAt.Equal(got.Images[0].CreatedAt)) {
			t.Errorf("export %+v", e.Images)
		}
	}

	if err := s.RemoveImage(ctx, other.ID, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("removed the image of a different task: %v", err)
	}
	if err := s.RemoveImage(ctx, task.ID, id); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.ImageData(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after the removal: %v", err)
	}
}
