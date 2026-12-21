// Package notes reads a project's Notes page: Markdown with two additions, task IDs
// such as [NL-11] and type tags such as #bug. It finds the lines that can become
// tasks, and it rewrites a line when it becomes one. It does not touch the database,
// so the page that the server shows and the change that the store makes read the
// Markdown in the same way.
package notes

import (
	"errors"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/extension"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/text"
	"github.com/yuin/goldmark/v2/util"
)

// TaskRef is a task ID in the notes, for example [NL-11].
type TaskRef struct {
	ast.BaseInline
	Ref string // NL-11
	Len int    // the length of [NL-11] in the source
}

// KindTaskRef is the node kind of a TaskRef.
var KindTaskRef = ast.NewNodeKind("TaskRef")

func (n *TaskRef) Kind() ast.NodeKind { return KindTaskRef }

func (n *TaskRef) Dump(_ []byte) *ast.NodeDump {
	return ast.NewNodeDump(n, map[string]any{"Ref": n.Ref})
}

// TypeTag is a type tag in the notes, for example #bug.
type TypeTag struct {
	ast.BaseInline
	Tag  string // the tag as written, for example #bug
	Type string // the task type that it sets: feature, enhancement or bugfix
}

// KindTypeTag is the node kind of a TypeTag.
var KindTypeTag = ast.NewNodeKind("TypeTag")

func (n *TypeTag) Kind() ast.NodeKind { return KindTypeTag }

func (n *TypeTag) Dump(_ []byte) *ast.NodeDump {
	return ast.NewNodeDump(n, map[string]any{"Tag": n.Tag})
}

// A task ID is a project key in capitals, a dash and a number, in square brackets.
var refPattern = regexp.MustCompile(`^\[([A-Z][A-Z0-9]{1,3}-[1-9][0-9]{0,8})\]`)

type refParser struct{}

func (refParser) Trigger() []byte { return []byte{'['} }

func (refParser) Parse(_ ast.Node, block text.Reader, _ parser.Context) ast.Node {
	line, _ := block.PeekLine()
	m := refPattern.FindSubmatch(line)
	if m == nil {
		return nil
	}
	// [NL-11](url) and [NL-11][label] are links, and [NL-11]: url defines one.
	if len(line) > len(m[0]) && strings.IndexByte("([:", line[len(m[0])]) >= 0 {
		return nil
	}
	n := &TaskRef{Ref: string(m[1]), Len: len(m[0])}
	n.Init(n)
	block.Advance(len(m[0]))
	return n
}

// TypeTags maps each type tag, in small letters, to the type that it sets.
var TypeTags = map[string]string{
	"bug":         "bugfix",
	"bugfix":      "bugfix",
	"enhancement": "enhancement",
	"feature":     "feature",
}

var tagPattern = regexp.MustCompile(`^#([A-Za-z]+)`)

type tagParser struct{}

func (tagParser) Trigger() []byte { return []byte{'#'} }

func (tagParser) Parse(_ ast.Node, block text.Reader, _ parser.Context) ast.Node {
	// A tag starts a word: "a#bug" is not a tag.
	if r := block.PrecedingCharacter(); !unicode.IsSpace(r) {
		return nil
	}
	line, _ := block.PeekLine()
	m := tagPattern.FindSubmatch(line)
	if m == nil {
		return nil
	}
	typ, ok := TypeTags[strings.ToLower(string(m[1]))]
	// And it ends a word: "#bugs" and "#bug-ish" are not tags.
	if !ok || (len(line) > len(m[0]) && isWordByte(line[len(m[0])])) {
		return nil
	}
	n := &TypeTag{Tag: string(m[0]), Type: typ}
	n.Init(n)
	block.Advance(len(m[0]))
	return n
}

func isWordByte(b byte) bool {
	return b == '_' || b == '-' || b >= '0' && b <= '9' || b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z' || b >= 0x80
}

// The parsers come before the link parser (200), which also starts at '['.
var mdParser = parser.New(
	parser.WithExtensions(extension.NewGFMParser()),
	parser.WithInlineParsers(
		util.Prioritized[parser.InlineParser](refParser{}, 100),
		util.Prioritized[parser.InlineParser](tagParser{}, 100),
	),
)

// Parse reads the Markdown of a Notes page.
func Parse(src []byte) ast.Node { return mdParser.Parse(src) }

var descParser = parser.New(
	parser.WithExtensions(extension.NewGFMParser()),
	parser.WithInlineParsers(util.Prioritized[parser.InlineParser](refParser{}, 100)),
)

// ParseDescription reads the Markdown of a task description. Task IDs work as in the
// notes; a type tag such as #bug is plain text, because a description makes no tasks.
func ParseDescription(src []byte) ast.Node { return descParser.Parse(src) }

// Line is a line of the notes that can become a task: a paragraph, or the text of a
// list item. A long paragraph covers several lines of the source.
type Line struct {
	Para  *ast.Paragraph
	First int      // the first line in the source, counted from 1
	Last  int      // the last line in the source
	Ref   *TaskRef // the task ID at the end of the line, or nil
	Tags  []*TypeTag
}

// Lines gives the lines that can become tasks, in the order of the page. Headings,
// code and tables are not lines.
func Lines(root ast.Node, src []byte) []Line {
	starts := []int{0}
	for i, b := range src {
		if b == '\n' {
			starts = append(starts, i+1)
		}
	}
	lineOf := func(off int) int { return sort.Search(len(starts), func(i int) bool { return starts[i] > off }) }

	var lines []Line
	_ = ast.Walk(root, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		p, ok := n.(*ast.Paragraph)
		if !entering || !ok {
			return ast.WalkContinue, nil
		}
		segs := p.Source()
		if len(segs) == 0 {
			return ast.WalkSkipChildren, nil
		}
		l := Line{Para: p, First: lineOf(segs[0].Start), Last: lineOf(segs[len(segs)-1].Start)}
		if ref, ok := p.LastChild().(*TaskRef); ok {
			l.Ref = ref
		}
		_ = ast.Walk(p, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
			if t, ok := c.(*TypeTag); ok && entering {
				l.Tags = append(l.Tags, t)
			}
			return ast.WalkContinue, nil
		})
		lines = append(lines, l)
		return ast.WalkSkipChildren, nil
	})
	return lines
}

// Refs gives the task IDs in the notes or a description, each once.
func Refs(root ast.Node) []string {
	seen := map[string]bool{}
	var refs []string
	_ = ast.Walk(root, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if r, ok := n.(*TaskRef); ok && entering && !seen[r.Ref] {
			seen[r.Ref] = true
			refs = append(refs, r.Ref)
		}
		return ast.WalkContinue, nil
	})
	return refs
}

// Errors of Plan. Their text is for the user.
var (
	ErrNoLine  = errors.New("There is no text on that line to make a task from. Headings and code cannot become tasks.")
	ErrNoText  = errors.New("That line has only a type tag. Write what the task is.")
	ErrTagKept = errors.New("Taking the type tag out would change what kind of line this is. Move the tag to the end of the line.")
)

// HasTaskError means that the line already has a task.
type HasTaskError struct{ Ref string }

func (e *HasTaskError) Error() string { return "That line already has a task, " + e.Ref + "." }

// Task is a task to make from a line of the notes.
type Task struct {
	Title string
	Type  string // from the line's type tag; "" when it has none
	Line  int    // the first line in the source

	src   string
	edits []edit // the type tags to take out and the escapes to add, in order
	end   int    // where the task ID goes
	start int    // where the text of the line starts, after any list marker
	last  int    // the last line in the source
}

// An edit replaces src[start:stop] with text. The edits of a Task are in order and do
// not overlap.
type edit struct {
	start, stop int
	text        string
}

// Plan reads the line of the notes that contains source line n, counted from 1, and
// gives the task to make from it. The title is the text of the line without its list
// marker, checkbox and type tags.
func Plan(src string, n int) (Task, error) {
	b := []byte(src)
	for _, l := range Lines(Parse(b), b) {
		if n < l.First || n > l.Last {
			continue
		}
		if l.Ref != nil {
			return Task{}, &HasTaskError{Ref: l.Ref.Ref}
		}
		t := Task{Line: l.First, src: src}
		segs := l.Para.Source()
		for _, tag := range l.Tags {
			if t.Type == "" {
				t.Type = tag.Type
			}
			e := tagEdit(src, tag, lineStart(segs, tag.Pos()))
			// Tags next to each other, as in "fix #bug #feature", may both take the
			// space between them.
			if n := len(t.edits); n > 0 && e.start <= t.edits[n-1].stop {
				t.edits[n-1].stop = max(t.edits[n-1].stop, e.stop)
				continue
			}
			t.edits = append(t.edits, e)
		}
		var title strings.Builder
		for _, s := range segs {
			// An edit may reach past the segment by the space next to the tag.
			pos := s.Start
			for _, e := range t.edits {
				if e.text == "" && e.start < s.Stop && e.stop > s.Start {
					title.WriteString(src[pos:max(e.start, pos)])
					title.WriteByte(' ')
					pos = min(max(e.stop, pos), s.Stop)
				}
			}
			title.WriteString(src[pos:s.Stop])
			title.WriteByte(' ')
		}
		t.Title = strings.Join(strings.Fields(checkbox.ReplaceAllString(title.String(), "")), " ")
		if t.Title == "" {
			return Task{}, ErrNoText
		}
		t.end = segs[len(segs)-1].TrimRightSpace(b).Stop
		t.start, t.last = segs[0].Start, l.Last
		if !t.keepsLine() {
			// Only now, so that "- #bug *soon* fix" keeps its emphasis.
			t.edits = escapeStarts(src, segs, t.edits)
			if !t.keepsLine() {
				return Task{}, ErrTagKept
			}
		}
		return t, nil
	}
	return Task{}, ErrNoLine
}

// A task-list checkbox at the start of a list item: - [ ] or - [x].
var checkbox = regexp.MustCompile(`^\s*\[[ xX]\]\s+`)

// tagEdit covers a type tag and one space next to it: the space after it, so that
// "- #bug fix it" keeps its list marker, or else the space before it, so that
// "fix it #bug" becomes "fix it". A tag at the start of a line never takes the space
// before it, which belongs to the list marker or the quote marker.
func tagEdit(src string, tag *TypeTag, atStart bool) edit {
	e := edit{start: tag.Pos(), stop: tag.Pos() + len(tag.Tag)}
	if e.stop < len(src) && isSpace(src[e.stop]) {
		e.stop++
	} else if !atStart && e.start > 0 && isSpace(src[e.start-1]) {
		e.start--
	}
	return e
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' }

// lineStart tells whether pos is where the text of one of the paragraph's lines
// starts, after any list marker, quote marker or indent.
func lineStart(segs []text.Segment, pos int) bool {
	for _, s := range segs {
		if s.Start == pos {
			return true
		}
	}
	return false
}

// escapeStarts makes the text that follows a type tag at the start of a line stay
// text. Plan uses it only when the line would otherwise change. Without the tag, "- #bug # of players" would start with "# " and become a
// heading, and "#bug 1. step" would become a numbered list. Each such edit also takes
// the spaces after the tag, and a backslash goes before the punctuation that could
// start a block.
func escapeStarts(src string, segs []text.Segment, edits []edit) []edit {
	var out []edit
	for _, e := range edits {
		if !lineStart(segs, e.start) {
			out = append(out, e)
			continue
		}
		for e.stop < len(src) && isSpace(src[e.stop]) {
			e.stop++
		}
		out = append(out, e)
		if at := markerAt(src[e.stop:]); at >= 0 {
			out = append(out, edit{start: e.stop + at, stop: e.stop + at, text: `\`})
		}
	}
	return out
}

// markerAt gives where in rest a backslash makes its start plain text, or -1 when it
// needs none. ASCII punctuation is escaped where it stands. A number is escaped at the
// "." or ")" after it, which would make it a list item.
func markerAt(rest string) int {
	if rest == "" || rest[0] == '\n' {
		return -1
	}
	c := rest[0]
	if c < 0x80 && (unicode.IsPunct(rune(c)) || unicode.IsSymbol(rune(c))) {
		return 0
	}
	i := 0
	for i < len(rest) && i < 10 && rest[i] >= '0' && rest[i] <= '9' {
		i++
	}
	if i > 0 && i < len(rest) && (rest[i] == '.' || rest[i] == ')') {
		return i
	}
	return -1
}

// keepsLine tells whether the rewritten notes still have the line as the same kind of
// line, on the same source lines, with its text starting at the same place and the
// task ID at its end. Edits come only after that start, so it does not move.
func (t Task) keepsLine() bool {
	const probe = "ZZ-1"
	out := []byte(t.Apply(probe))
	for _, l := range Lines(Parse(out), out) {
		if l.First == t.Line {
			return l.Last == t.last && l.Para.Source()[0].Start == t.start &&
				l.Ref != nil && l.Ref.Ref == probe
		}
	}
	return false
}

// Apply gives the notes with the task ID written at the end of the line, and the
// type tags of the line taken out.
func (t Task) Apply(ref string) string {
	var head strings.Builder
	pos := 0
	for _, e := range t.edits {
		head.WriteString(t.src[pos:max(e.start, pos)])
		head.WriteString(e.text)
		pos = max(e.stop, pos)
	}
	end := max(t.end, pos) // a tag at the end of the line may take the space after it
	head.WriteString(t.src[pos:end])
	return strings.TrimRight(head.String(), " \t") + " [" + ref + "]" + t.src[end:]
}
