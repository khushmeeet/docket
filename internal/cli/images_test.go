package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/khushmeeet/docket/internal/api"
)

func TestImages(tt *testing.T) {
	t := newTester(tt)
	tt.Setenv("TMPDIR", tt.TempDir())
	src := tt.TempDir()
	write := func(name, data string) string {
		file := filepath.Join(src, name)
		if err := os.WriteFile(file, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
		return file
	}
	const png = "\x89PNG\r\n\x1a\n"
	a, b, text := write("shot one.png", png+"a"), write("b.png", png+strings.Repeat("b", 2000)), write("x.png", "text")
	big := write("big.png", "")
	if err := os.Truncate(big, api.MaxImageSize+1); err != nil {
		t.Fatal(err)
	}
	t.ok("project", "add", "Nightlight", "--key", "NL")
	t.ok("add", "Task", "-p", "NL")
	t.contains(t.ok("image", "get", "NL-1"), "NL-1 has no images.")

	// A file that is missing or too large stops the command before it adds the others.
	t.fails(1, "no such file", "image", "add", "NL-1", a, filepath.Join(src, "none.png"))
	t.fails(4, "too large", "image", "add", "NL-1", a, big)
	t.fails(4, "not a PNG", "image", "add", "NL-1", text)
	t.fails(3, "No task", "image", "add", "NL-9", a)
	if n := len(t.task("NL-1").Images); n != 0 {
		t.Fatalf("%d images after refused commands", n)
	}

	t.contains(t.ok("image", "add", "NL-1", a, b), "Images (2)\n1. shot one.png  image/png  1 KB\n2. b.png  image/png  2 KB\n")
	t.contains(t.ok("show", "NL-1"), "Images (2)\n1. shot one.png", "dk image get NL-1")

	files := strings.Split(strings.TrimSpace(t.ok("image", "get", "NL-1")), "\n")
	if len(files) != 2 || !filepath.IsAbs(files[0]) || filepath.Base(files[0]) != "1-shot one.png" {
		t.Fatalf("files %q", files)
	}
	if data, err := os.ReadFile(files[0]); err != nil || string(data) != png+"a" {
		t.Errorf("file %q: %v", data, err)
	}

	dir := filepath.Join(tt.TempDir(), "new")
	var saved []savedImage
	if err := json.Unmarshal([]byte(t.ok("image", "get", "NL-1", "2", "--dir", dir, "--json")), &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved) != 1 || saved[0].Number != 2 || saved[0].Path != filepath.Join(dir, "2-b.png") {
		t.Errorf("saved %+v", saved)
	}
	t.fails(1, "file exists", "image", "get", "NL-1", "2", "--dir", dir)
	t.fails(3, "has no image 3", "image", "get", "NL-1", "3")
	t.fails(2, "image get, image add", "image")
}
