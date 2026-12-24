package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// Export is all of Docket's data but the image files, for the JSON export.
type Export struct {
	ExportedAt time.Time       `json:"exported_at"`
	Projects   []ExportProject `json:"projects"`
	Tasks      []ExportTask    `json:"tasks"`
	Notes      []ExportNote    `json:"notes"`
}

type ExportProject struct {
	Key        string     `json:"key"`
	Name       string     `json:"name"`
	Color      string     `json:"color"`
	NextSeq    int        `json:"next_seq"`
	ArchivedAt *time.Time `json:"archived_at"`
}

type ExportTask struct {
	ID         string            `json:"id"`
	Project    string            `json:"project"`
	Title      string            `json:"title"`
	Type       string            `json:"type"`
	Status     string            `json:"status"`
	Flagged    bool              `json:"flagged"`
	Body       string            `json:"body"`
	CreatedAt  time.Time         `json:"created_at"`
	UpdatedAt  time.Time         `json:"updated_at"`
	DoneAt     *time.Time        `json:"done_at"`
	ArchivedAt *time.Time        `json:"archived_at"`
	Checklist  []ExportChecklist `json:"checklist"`
	Images     []ExportImage     `json:"images"`
}

type ExportChecklist struct {
	Text string `json:"text"`
	Done bool   `json:"done"`
}

// ExportImage names an image of a task. The export does not have its data, which can be
// too much for one JSON file: URL gives it, and a pg_dump backup has it.
type ExportImage struct {
	Name      string    `json:"name"`
	Type      string    `json:"type"`
	Size      int       `json:"size"`
	URL       string    `json:"url"`
	CreatedAt time.Time `json:"created_at"`
}

type ExportNote struct {
	Project   string    `json:"project"`
	Body      string    `json:"body"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Export reads all data in one transaction, so the file is consistent.
func (s *Store) Export(ctx context.Context) (Export, error) {
	out := Export{ExportedAt: time.Now().UTC()}
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, `SELECT key, name, color, next_seq, archived_at FROM projects ORDER BY id`)
		var err error
		if out.Projects, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ExportProject]); err != nil {
			return err
		}

		rows, _ = tx.Query(ctx, `
			SELECT p.key || '-' || t.seq, p.key, t.title, t.type::text, t.status::text, t.flagged, t.body,
			       t.created_at, t.updated_at, t.done_at, t.archived_at,
			       coalesce((SELECT json_agg(json_build_object('text', ci.text, 'done', ci.done) ORDER BY ci.position)
			                 FROM checklist_items ci WHERE ci.task_id = t.id), '[]'),
			       coalesce((SELECT json_agg(json_build_object('name', i.name, 'type', i.type, 'size', i.size,
			                                                   'url', '/images/' || i.id || '?v=' || (extract(epoch FROM i.created_at) * 1000000)::bigint, 'created_at', i.created_at) ORDER BY i.id)
			                 FROM task_images i WHERE i.task_id = t.id), '[]')
			FROM tasks t JOIN projects p ON p.id = t.project_id ORDER BY p.id, t.seq`)
		if out.Tasks, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ExportTask]); err != nil {
			return err
		}

		rows, _ = tx.Query(ctx, `SELECT p.key, n.body, n.updated_at FROM notes n JOIN projects p ON p.id = n.project_id ORDER BY p.id`)
		out.Notes, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ExportNote])
		return err
	})
	return out, err
}
