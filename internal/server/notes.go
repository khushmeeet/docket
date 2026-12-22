package server

import (
	"bytes"
	"fmt"
	"html/template"
	"io"

	"github.com/khushmeeet/docket/internal/notes"
	"github.com/khushmeeet/docket/internal/store"
	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/extension"
	"github.com/yuin/goldmark/v2/renderer"
	"github.com/yuin/goldmark/v2/renderer/html"
)

// renderNotes gives the HTML of a Notes page. Each line that can become a task is an
// element with data-line, its first line in the source, which the Make task form sends.
// A task ID at the end of a line shows as a chip with the status of the task; a line
// whose task is done is grey. link gives the address of a task. With editable, a line with no task has a Make task button.
func renderNotes(src []byte, root ast.Node, refs map[string]store.NoteRef, link func(ref string) string, editable bool) (template.HTML, error) {
	lines := map[*ast.Paragraph]notes.Line{}
	trailing := map[*notes.TaskRef]bool{}
	for _, l := range notes.Lines(root, src) {
		lines[l.Para] = l
		if l.Ref != nil {
			trailing[l.Ref] = true
		}
	}

	para := func(w io.Writer, _ []byte, n ast.Node, entering bool, _ renderer.Context) (ast.WalkStatus, error) {
		l := lines[n.(*ast.Paragraph)]
		tag := "p"
		if html.IsInTightBlock(n) {
			tag = "div"
		}
		if entering {
			class, attrs := "note-line", ""
			if l.Ref != nil {
				attrs = fmt.Sprintf(` data-ref="%s"`, l.Ref.Ref)
				if refs[l.Ref.Ref].Status == store.StatusDone {
					class += " is-done"
				}
			}
			fmt.Fprintf(w, `<%s class="%s" data-row data-line="%d" data-last="%d"%s><span class="text">`, tag, class, l.First, l.Last, attrs)
			return ast.WalkContinue, nil
		}
		io.WriteString(w, `</span>`)
		switch {
		case l.Ref != nil:
			io.WriteString(w, chip(l.Ref.Ref, refs, link, true))
		case editable:
			fmt.Fprintf(w, `<button type="submit" form="note-make" name="line" value="%d" class="btn btn-primary btn-small make" data-make>Make task<kbd class="kbd">⌘↵</kbd></button>`, l.First)
		}
		fmt.Fprintf(w, "</%s>\n", tag)
		return ast.WalkContinue, nil
	}

	tag := func(w io.Writer, _ []byte, n ast.Node, entering bool, _ renderer.Context) (ast.WalkStatus, error) {
		if entering {
			fmt.Fprintf(w, `<span class="note-tag">%s</span>`, template.HTMLEscapeString(n.(*notes.TypeTag).Tag))
		}
		return ast.WalkContinue, nil
	}

	r := html.New(
		html.WithExtensions(extension.NewGFMHTMLRenderer()),
		html.WithNodeRenderers(map[ast.NodeKind]html.NodeRenderer{
			ast.KindParagraph: html.NodeRendererFunc(para),
			notes.KindTaskRef: refRenderer(refs, link, trailing),
			notes.KindTypeTag: html.NodeRendererFunc(tag),
		}),
	)
	var buf bytes.Buffer
	if err := r.Render(&buf, src, root); err != nil {
		return "", err
	}
	return template.HTML(buf.String()), nil //nolint:gosec // goldmark escapes text and leaves out raw HTML
}

// refRenderer shows each task ID in the text as a chip. It leaves out the ones in skip.
func refRenderer(refs map[string]store.NoteRef, link func(ref string) string, skip map[*notes.TaskRef]bool) html.NodeRenderer {
	return html.NodeRendererFunc(func(w io.Writer, _ []byte, n ast.Node, entering bool, _ renderer.Context) (ast.WalkStatus, error) {
		if r := n.(*notes.TaskRef); entering && !skip[r] {
			io.WriteString(w, chip(r.Ref, refs, link, false))
		}
		return ast.WalkContinue, nil
	})
}

// renderDescription gives the HTML of a task description, with a chip for each task ID
// such as [NL-11]. Raw HTML and dangerous links are left out, which is goldmark's default.
func renderDescription(src []byte, root ast.Node, refs map[string]store.NoteRef, link func(ref string) string) (template.HTML, error) {
	r := html.New(
		html.WithExtensions(extension.NewGFMHTMLRenderer()),
		html.WithNodeRenderers(map[ast.NodeKind]html.NodeRenderer{notes.KindTaskRef: refRenderer(refs, link, nil)}),
	)
	var buf bytes.Buffer
	if err := r.Render(&buf, src, root); err != nil {
		return "", err
	}
	return template.HTML(buf.String()), nil //nolint:gosec // goldmark escapes text and leaves out raw HTML
}

// chip shows a task ID in the notes or a description. A task that exists is a link with its status icon;
// at the end of a line, Enter on the selected line opens it. An ID with no task stays text.
func chip(ref string, refs map[string]store.NoteRef, link func(ref string) string, last bool) string {
	info, ok := refs[ref]
	if !ok {
		return fmt.Sprintf(`<span class="chip chip-missing" title="No task has this ID">%s</span>`, ref)
	}
	class, title, open, label := "chip", "", "", info.Status.Label()
	if info.Archived {
		class, title, label = "chip chip-archived", ` title="Archived"`, label+", archived"
	}
	if last {
		open = " data-open"
	}
	return fmt.Sprintf(`<a href="%s" class="%s"%s%s><svg width="12" height="12" viewBox="0 0 14 14" role="img" aria-label="%s">%s</svg>%s</a>`,
		template.HTMLEscapeString(link(ref)), class, title, open, label, statusPaths[info.Status], ref)
}
