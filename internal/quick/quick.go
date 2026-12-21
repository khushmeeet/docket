// Package quick reads a quick-add line from the command palette, for example
// "hr fix log tailing #bug": a project key, the title and a type tag.
package quick

import (
	"strings"

	"github.com/khushmeeet/docket/internal/notes"
)

// Task is a quick-add line, read.
type Task struct {
	Key   string // the project key in capitals, from the first word; "" when it is not a key
	Title string
	Type  string // feature, enhancement or bugfix; "" when the line has no type tag
}

// Parse reads a line. The first word is the project key when isKey says so: capitals
// do not matter. A type tag (#feature, #enhancement, #bug or #bugfix) can be
// anywhere; it leaves the title. With two type tags, the last one counts.
func Parse(line string, isKey func(key string) bool) Task {
	var t Task
	words := strings.Fields(line)
	if len(words) > 0 && isKey(strings.ToUpper(words[0])) {
		t.Key = strings.ToUpper(words[0])
		words = words[1:]
	}
	title := words[:0:0]
	for _, w := range words {
		lower := strings.ToLower(w)
		if typ, ok := notes.TypeTags[strings.TrimPrefix(lower, "#")]; ok && strings.HasPrefix(lower, "#") {
			t.Type = typ
			continue
		}
		title = append(title, w)
	}
	t.Title = strings.Join(title, " ")
	return t
}
