package server

import (
	"bytes"
	"fmt"
	"html/template"
	"net/url"
	"strings"
	"time"

	"github.com/khushmeeet/docket/internal/store"
	"github.com/yuin/goldmark/v2/extension"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/renderer/html"
)

// Markdown renders task descriptions. Raw HTML and dangerous links are left out,
// which is goldmark's default.
var (
	mdParser   = parser.New(parser.WithExtensions(extension.NewGFMParser()))
	mdRenderer = html.New(html.WithExtensions(extension.NewGFMHTMLRenderer()))
)

func markdown(src string) template.HTML {
	if src == "" {
		return ""
	}
	var buf bytes.Buffer
	if err := mdRenderer.Render(&buf, []byte(src), mdParser.Parse([]byte(src))); err != nil {
		return template.HTML("<p>" + template.HTMLEscapeString(src) + "</p>")
	}
	return template.HTML(buf.String()) //nolint:gosec // goldmark escapes raw HTML in safe mode
}

// Status icons and project dots use fixed colors that read in both themes.
var statusPaths = map[store.Status]string{
	store.StatusInbox: `<circle cx="7" cy="7" r="5.5" fill="none" stroke="#5F9FF0" stroke-width="1.6" stroke-dasharray="2 2"></circle>`,
	store.StatusTodo:  `<circle cx="7" cy="7" r="5.5" fill="none" stroke="#A89F90" stroke-width="1.6"></circle>`,
	store.StatusDoing: `<circle cx="7" cy="7" r="5.5" fill="none" stroke="#D99A22" stroke-width="1.6"></circle><path d="M7 1.5a5.5 5.5 0 0 1 0 11z" fill="#D99A22"></path>`,
	store.StatusDone:  `<circle cx="7" cy="7" r="6" fill="#4FA864"></circle><path d="M4.3 7.2l1.8 1.8 3.6-3.8" fill="none" stroke="#FFFFFF" stroke-width="1.5" stroke-linecap="round"></path>`,
}

// statusColors are the colors of the status icons, for the dots at the top of the board columns.
var statusColors = map[store.Status]string{
	store.StatusInbox: "#5F9FF0",
	store.StatusTodo:  "#A89F90",
	store.StatusDoing: "#D99A22",
	store.StatusDone:  "#4FA864",
}

// statusIcon is the icon at the start of a task row. Screen readers read its status.
func statusIcon(s store.Status) template.HTML {
	return template.HTML(fmt.Sprintf(`<svg class="status" width="14" height="14" viewBox="0 0 14 14" role="img" aria-label="%s">%s</svg>`,
		s.Label(), statusPaths[s]))
}

// statusGlyph is a status icon next to its name, so screen readers skip it.
func statusGlyph(s store.Status) template.HTML {
	return template.HTML(fmt.Sprintf(`<svg width="13" height="13" viewBox="0 0 14 14" aria-hidden="true">%s</svg>`, statusPaths[s]))
}

const (
	flagIconHTML    = `<svg class="flag" width="13" height="13" viewBox="0 0 14 14" role="img" aria-label="Flagged"><path d="M3.5 12.5V2h7l-1.6 2.8 1.6 2.7h-7" fill="#FCD9CC" stroke="#CF6646" stroke-width="1.4" stroke-linejoin="round"></path></svg>`
	typeGlyphHTML   = `<svg width="13" height="13" viewBox="0 0 14 14" stroke-linejoin="round" aria-hidden="true"><path d="M1.75 7.25V2.25a.5.5 0 0 1 .5-.5h5l5 5-5.5 5.5z" fill="none" stroke="currentColor" stroke-width="1.4"></path><circle cx="4.75" cy="4.75" r="1" fill="currentColor"></circle></svg>`
	chevronHTML     = `<svg width="9" height="9" viewBox="0 0 10 10" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true" style="opacity: 0.6"><path d="M2.5 4l2.5 2.5L7.5 4"></path></svg>`
	plusIconHTML    = `<svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="3" stroke-linecap="round" aria-hidden="true"><path d="M12 5v14M5 12h14"></path></svg>`
	checkIconHTML   = `<svg width="11" height="11" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="3" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M5 12.5l4.5 4.5L19 7.5"></path></svg>`
	closeIconHTML   = `<svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.6" stroke-linecap="round" aria-hidden="true"><path d="M6 6l12 12M18 6L6 18"></path></svg>`
	searchIconHTML  = `<svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" aria-hidden="true"><circle cx="11" cy="11" r="6.5"></circle><path d="M16 16l4.5 4.5"></path></svg>`
	viewIconHTML    = `<svg width="14" height="14" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.8" aria-hidden="true"><circle cx="10" cy="10" r="7"></circle><circle cx="10" cy="10" r="2.5"></circle></svg>`
	archiveIconHTML = `<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="3" y="4" width="18" height="5" rx="1"></rect><path d="M5 9v10a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1V9"></path><path d="M10 13h4"></path></svg>`
	editIconHTML    = `<svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M4 20h4L19 9l-4-4L4 16z"></path><path d="M13.5 6.5l4 4"></path></svg>`
)

var funcs = template.FuncMap{
	"statusIcon":  statusIcon,
	"statusGlyph": statusGlyph,
	"flagIcon":    func() template.HTML { return flagIconHTML },
	"typeGlyph":   func() template.HTML { return typeGlyphHTML },
	"chevron":     func() template.HTML { return chevronHTML },
	"plusIcon":    func() template.HTML { return plusIconHTML },
	"closeIcon":   func() template.HTML { return closeIconHTML },
	"checkIcon":   func() template.HTML { return checkIconHTML },
	"statusColor": func(s store.Status) string { return statusColors[s] },
	"editIcon":    func() template.HTML { return editIconHTML },
	"searchIcon":  func() template.HTML { return searchIconHTML },
	"viewIcon":    func() template.HTML { return viewIconHTML },
	"archiveIcon": func() template.HTML { return archiveIconHTML },
	"markdown":    markdown,
	"searchURL":   searchURL,
	"lower":       strings.ToLower,
	// taskHref is the address of a task, from its ID: the project list with the task open.
	"taskHref": func(ref string) string {
		key, seq, ok := store.ParseRef(ref)
		if !ok {
			return "/"
		}
		return fmt.Sprintf("/p/%s/%d", key, seq)
	},
	"statuses":  func() []store.Status { return store.Statuses },
	"types":     func() []store.Type { return store.Types },
	"inc":       func(i int) int { return i + 1 },
	"shortDate": func(t *time.Time) string { return t.Local().Format("2 Jan") },
	"plural": func(n int, one, many string) string {
		if n == 1 {
			return fmt.Sprintf("%d %s", n, one)
		}
		return fmt.Sprintf("%d %s", n, many)
	},
	"dict": func(kv ...any) (map[string]any, error) {
		if len(kv)%2 != 0 {
			return nil, fmt.Errorf("dict: odd number of arguments")
		}
		m := make(map[string]any, len(kv)/2)
		for i := 0; i < len(kv); i += 2 {
			k, ok := kv[i].(string)
			if !ok {
				return nil, fmt.Errorf("dict: key %v is not a string", kv[i])
			}
			m[k] = kv[i+1]
		}
		return m, nil
	},
	// usedExcept leaves the project's own key out of the keys in use, for Edit project.
	"usedExcept": func(used, key string) string {
		var out []string
		for _, pair := range strings.Split(used, ";") {
			if !strings.HasPrefix(pair, key+":") {
				out = append(out, pair)
			}
		}
		return strings.Join(out, ";")
	},
	// withDialog gives the current page's URL with a dialog open. Links use it, so
	// the dialogs also open without JavaScript.
	"withDialog": func(uri, name string) string {
		u, err := url.Parse(uri)
		if err != nil {
			return "/?dialog=" + url.QueryEscape(name)
		}
		q := u.Query()
		for _, k := range dialogParams {
			q.Del(k)
		}
		q.Set("dialog", name)
		u.RawQuery = q.Encode()
		return u.RequestURI()
	},
}

// dialogParams carry a dialog and its rejected input back to the page, after a failed form.
// "made" carries the ID of a new task, and "moved" the new ID of a moved one, for the note that names it.
var dialogParams = []string{"dialog", "err", "field", "sig", "name", "key", "color", "title", "type", "project", "made", "moved"}
