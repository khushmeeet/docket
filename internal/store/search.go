package store

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Marks around the matching words in SearchHit.Title and SearchHit.Snippet. The server
// turns them into <mark> elements after it escapes the text.
const (
	MarkStart = "\x02"
	MarkEnd   = "\x03"
)

// SearchQuery is what to look for. Text is the words that the user typed.
type SearchQuery struct {
	Text      string
	Status    string // "" for all, "open" or "done"
	Archived  bool   // also the archived tasks, and the tasks of archived projects
	ProjectID int64  // 0 for all projects
	Limit     int
}

// SearchHit is one task that matches, with the matching words marked.
type SearchHit struct {
	Task
	Title   string // the title, with MarkStart and MarkEnd around the matches
	Snippet string // the words of the description that match, when the title does not
}

// SearchResult is the tasks that match, at most Limit of them.
type SearchResult struct {
	Hits     []SearchHit
	Total    int // all matches that show, also those past the limit
	Archived int // archived matches that do not show, because Archived was false
}

// tsQuery makes a full-text query in which each word typed is a prefix, so results show
// while the user types. Each word is quoted, so no character of it is an operator.
func tsQuery(text string) string {
	var parts []string
	for _, w := range strings.Fields(text) {
		w = strings.NewReplacer(`\`, `\\`, `'`, `''`).Replace(w)
		parts = append(parts, "'"+w+"':*")
	}
	return strings.Join(parts, " & ")
}

const (
	titleMarks   = "HighlightAll=true, StartSel=" + MarkStart + ", StopSel=" + MarkEnd
	snippetMarks = `MaxWords=16, MinWords=6, MaxFragments=1, FragmentDelimiter=" … ", StartSel=` + MarkStart + ", StopSel=" + MarkEnd
)

// Search finds tasks by the words in their titles and descriptions, with PostgreSQL
// full-text search. A task ID, for example NL-14, also finds that task. Open tasks
// come first, then the best matches.
func (s *Store) Search(ctx context.Context, q SearchQuery) (SearchResult, error) {
	var res SearchResult
	if strings.TrimSpace(q.Text) == "" {
		return res, nil
	}
	key, seq, _ := ParseRef(strings.TrimSpace(q.Text))
	if q.Limit <= 0 {
		q.Limit = 200
	}
	// matches has each task that matches, archived or not; shown leaves out the archived
	// ones unless the user asked for them.
	const matches = `
WITH q AS (SELECT to_tsquery('english', $1) AS q),
m AS (
  SELECT t.id, t.title, t.body, t.status, ts_rank(t.search, q.q) AS rank,
         (p.key = $2 AND t.seq = $3) AS exact,
         (t.archived_at IS NOT NULL OR p.archived_at IS NOT NULL) AS archived
  FROM tasks t JOIN projects p ON p.id = t.project_id CROSS JOIN q
  WHERE (t.search @@ q.q OR (p.key = $2 AND t.seq = $3))
    AND ($4 = '' OR ($4 = 'done') = (t.status = 'done'))
    AND ($5::bigint = 0 OR t.project_id = $5)
),
shown AS (SELECT * FROM m WHERE $6 OR NOT archived)`
	args := []any{tsQuery(q.Text), key, seq, q.Status, q.ProjectID, q.Archived}

	err := s.pool.QueryRow(ctx, matches+`
SELECT (SELECT count(*) FROM shown), (SELECT count(*) FROM m WHERE archived AND NOT $6)`, args...).Scan(&res.Total, &res.Archived)
	if err != nil || res.Total == 0 {
		return res, err
	}

	type marks struct {
		id             int64
		title, snippet string
	}
	rows, _ := s.pool.Query(ctx, matches+`,
top AS (SELECT * FROM shown ORDER BY exact DESC, status = 'done', rank DESC, id DESC LIMIT $7)
SELECT top.id, ts_headline('english', top.title, q.q, $8),
       CASE WHEN top.exact OR to_tsvector('english', top.title) @@ q.q THEN ''
            ELSE ts_headline('english', top.body, q.q, $9) END
FROM top CROSS JOIN q
ORDER BY top.exact DESC, top.status = 'done', top.rank DESC, top.id DESC`,
		append(args, q.Limit, titleMarks, snippetMarks)...)
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (marks, error) {
		var m marks
		err := row.Scan(&m.id, &m.title, &m.snippet)
		return m, err
	})
	if err != nil {
		return res, err
	}
	ids := make([]int64, len(found))
	for i, m := range found {
		ids[i] = m.id
	}
	tasks, err := s.tasks(ctx, `t.id = ANY($1)`, ids)
	if err != nil {
		return res, err
	}
	byID := make(map[int64]Task, len(tasks))
	for _, t := range tasks {
		byID[t.ID] = t
	}
	for _, m := range found {
		t, ok := byID[m.id]
		if !ok {
			continue // archived or changed between the two queries; the next search has it
		}
		res.Hits = append(res.Hits, SearchHit{Task: t, Title: m.title, Snippet: strings.Join(strings.Fields(m.snippet), " ")})
	}
	return res, nil
}
