package cli

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
	"math/rand/v2"
	"testing"

	"github.com/khushmeeet/docket/internal/api"
)

// noise makes an image that compresses badly, with a transparent corner.
func noise(w, h int) image.Image {
	r := rand.New(rand.NewPCG(1, 2))
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := range m.Pix {
		m.Pix[i] = byte(r.Uint32())
		if i%4 == 3 {
			m.Pix[i] = 255
		}
	}
	for y := range h / 4 {
		clear(m.Pix[m.PixOffset(0, y):m.PixOffset(w/4, y)])
	}
	return m
}

func TestShrinkImage(t *testing.T) {
	var p, j bytes.Buffer
	if err := png.Encode(&p, noise(1200, 600)); err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(&j, noise(1200, 600), &jpeg.Options{Quality: 100}); err != nil {
		t.Fatal(err)
	}
	// A camera's JPEG, with an Exif part after a different one.
	exif := []byte("\xff\xe1\x00\x0cExif\x00\x00turn")
	photo := append(append([]byte("\xff\xd8\xff\xfe\x00\x0eANIMALS acTL"), exif...), j.Bytes()[2:]...)

	for name, data := range map[string][]byte{"png": p.Bytes(), "jpeg": photo} {
		if len(data) <= api.MaxImageSize {
			t.Fatalf("%s: the test image has only %d bytes", name, len(data))
		}
		out, err := shrinkImage(data, api.MaxImageSize)
		if err != nil || len(out) > api.MaxImageSize {
			t.Fatalf("%s: %d bytes, %v", name, len(out), err)
		}
		m, err := jpeg.Decode(bytes.NewReader(out))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if b := m.Bounds(); b.Dx() < 400 || b.Dx() != 2*b.Dy() && b.Dx() != 2*b.Dy()+1 {
			t.Errorf("%s: size %v", name, b)
		}
		if r, _, _, _ := m.At(5, 5).RGBA(); name == "png" && r < 0xf000 {
			t.Errorf("%s: the transparent corner is not white", name)
		}
		if got := exifSegment(out); (name == "jpeg") != bytes.Equal(got, exif) {
			t.Errorf("%s: Exif part %q", name, got)
		}
	}
	for _, data := range []string{"", "text", "GIF89a", "\x89PNG\r\n\x1a\n\x00\x00\x00\x08acTL", "\xff\xd8\xff\xe1\xff\xff"} {
		if _, err := shrinkImage([]byte(data), 10); err == nil {
			t.Errorf("%q was shrunk", data)
		}
	}
}

func TestIsMoving(t *testing.T) {
	const sig = "\x89PNG\r\n\x1a\n"
	text := "\x00\x00\x00\x06tEXtANIMAL...." // a chunk with a comment
	for data, want := range map[string]bool{
		"GIF89a":                                true,
		sig + text + "\x00\x00\x00\x08acTL":     true,
		sig + text + "\x00\x00\x00\x04IDATacTL": false,
		sig + "\xff\xff\xff\xfftEXt":            false,
		"RIFF....WEBPVP8X....\x02":              true,
		"RIFF....WEBPVP8X....\x10ANIM":          false,
		"RIFF....WEBPVP8 ....":                  false,
		"\xff\xd8\xff\xfe\x00\x08ANIMAL":        false,
		"":                                      false,
	} {
		if got := isMoving([]byte(data)); got != want {
			t.Errorf("%q: got %v", data, got)
		}
	}
}

// A long screenshot keeps its width, which its text needs, when a lower quality is enough.
func TestShrinkLongImage(t *testing.T) {
	m := noise(640, 4000)
	var best bytes.Buffer
	if err := jpeg.Encode(&best, m, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	var p bytes.Buffer
	if err := png.Encode(&p, m); err != nil {
		t.Fatal(err)
	}
	limit := best.Len() * 3 / 4
	out, err := shrinkImage(p.Bytes(), limit)
	if err != nil || len(out) > limit {
		t.Fatalf("%d bytes, %v", len(out), err)
	}
	c, err := jpeg.DecodeConfig(bytes.NewReader(out))
	if err != nil || c.Width != 640 || c.Height != 4000 {
		t.Errorf("%d x %d, %v", c.Width, c.Height, err)
	}
}
