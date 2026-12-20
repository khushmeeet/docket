package store

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/khushmeeet/docket/internal/notes"
)

// Notes is the Notes page of a project: one Markdown text.
type Notes struct {
	Body      string
	UpdatedAt time.Time
}

// Version names the text that a page shows. A change sends it back, so that a change
// from an old page, for example in a second tab, does not overwrite a newer text.
func (n Notes) Version() int64 {
	if n.UpdatedAt.IsZero() {
		return 0
	}
	return n.UpdatedAt.UnixMicro()
}

const maxNotesLen = 100_000

// ErrNotesChanged means that the notes changed after the page that sent a change loaded.
var ErrNotesChanged = errors.New("The notes changed in another tab or window after this page loaded.")

// Notes gives the Notes page of a project.
func (s *Store) Notes(ctx context.Context, projectID int64) (Notes, error) {
	var n Notes
	err := s.pool.QueryRow(ctx, `SELECT body, updated_at FROM notes WHERE project_id = $1`, projectID).Scan(&n.Body, &n.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Notes{}, nil
	}
	return n, err
}

// SaveNotes replaces the text of the notes. version is the version that the user
// changed; if the notes changed after it, SaveNotes changes nothing and gives
// ErrNotesChanged. With makeLine above 0, it also makes a task from that line of the
// new text, as MakeTask does, and gives the task ID. If the task cannot be made, the
// text is not saved either.
func (s *Store) SaveNotes(ctx context.Context, projectID int64, body string, version int64, makeLine int) (string, error) {
	body = strings.ReplaceAll(body, "\r\n", "\n")
	if !utf8.ValidString(body) || strings.ContainsRune(body, 0) {
		return "", invalid("body", "The notes have characters that Docket cannot keep.")
	}
	if utf8.RuneCountInString(body) > maxNotesLen {
		return "", invalid("body", "The notes have more than %d characters. Move some of them to task descriptions.", maxNotesLen)
	}
	var ref string
	err := s.changeNotes(ctx, projectID, version, func(tx pgx.Tx, _ string) (string, error) {
		if makeLine <= 0 {
			return body, nil
		}
		var err error
		body, ref, err = makeTask(ctx, tx, projectID, body, makeLine)
		return body, err
	})
	return ref, err
}

// MakeTask makes a task from the line of the notes that contains source line n,
// counted from 1, and gives its ID. The task goes into Inbox with the text of the line
// as its title; a type tag such as #bug sets its type and leaves the line. The task ID
// goes at the end of the line, for example [NL-11].
func (s *Store) MakeTask(ctx context.Context, projectID int64, n int, version int64) (string, error) {
	var ref string
	err := s.changeNotes(ctx, projectID, version, func(tx pgx.Tx, body string) (string, error) {
		var err error
		body, ref, err = makeTask(ctx, tx, projectID, body, n)
		return body, err
	})
	return ref, err
}

func makeTask(ctx context.Context, tx pgx.Tx, projectID int64, body string, n int) (string, string, error) {
	plan, err := notes.Plan(body, n)
	if err != nil {
		return "", "", invalid("line", "%s", err.Error())
	}
	ref, err := insertTask(ctx, tx, projectID, plan.Title, Type(plan.Type), false)
	if err != nil {
		return "", "", err
	}
	return plan.Apply(ref), ref, nil
}

// changeNotes runs change on the text of the notes, and saves what it gives. It holds
// the row for the whole transaction, so two changes cannot both start from one text.
func (s *Store) changeNotes(ctx context.Context, projectID, version int64, change func(tx pgx.Tx, body string) (string, error)) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var cur Notes
		var archived bool
		err := tx.QueryRow(ctx, `SELECT n.body, n.updated_at, p.archived_at IS NOT NULL
			FROM notes n JOIN projects p ON p.id = n.project_id
			WHERE n.project_id = $1 FOR UPDATE OF n`, projectID).Scan(&cur.Body, &cur.UpdatedAt, &archived)
		if errors.Is(err, pgx.ErrNoRows) {
			// Each project gets its notes when it is made. This is for a row that went some other way.
			err = tx.QueryRow(ctx, `SELECT archived_at IS NOT NULL FROM projects WHERE id = $1`, projectID).Scan(&archived)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			if err == nil {
				_, err = tx.Exec(ctx, `INSERT INTO notes (project_id, updated_at) VALUES ($1, 'epoch') ON CONFLICT DO NOTHING`, projectID)
			}
		}
		if err != nil {
			return err
		}
		if archived {
			return invalid("project", "The project is archived. Restore it to change its notes.")
		}
		if cur.Version() != version {
			return ErrNotesChanged
		}
		body, err := change(tx, cur.Body)
		if err != nil {
			return err
		}
		body = strings.TrimRight(body, " \t\n")
		// The new version must differ from the old one, also within one microsecond.
		_, err = tx.Exec(ctx, `UPDATE notes SET body = $2,
			updated_at = greatest(clock_timestamp(), updated_at + interval '1 microsecond')
			WHERE project_id = $1`, projectID, body)
		return err
	})
}

// NoteRef is what the notes show of a task that they name.
type NoteRef struct {
	Status   Status
	Archived bool // the task, or its project, is archived
}

// NoteRefs looks up the tasks that the notes name, by their IDs. An ID with no task is not in the map.
func (s *Store) NoteRefs(ctx context.Context, refs []string) (map[string]NoteRef, error) {
	var keys []string
	var seqs []int32
	for _, r := range refs {
		if key, seq, ok := ParseRef(r); ok {
			keys, seqs = append(keys, key), append(seqs, int32(seq))
		}
	}
	out := map[string]NoteRef{}
	if len(keys) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT p.key || '-' || t.seq, t.status::text, t.archived_at IS NOT NULL OR p.archived_at IS NOT NULL
		FROM unnest($1::text[], $2::int[]) AS r (key, seq)
		JOIN projects p ON p.key = r.key
		JOIN tasks t ON t.project_id = p.id AND t.seq = r.seq`, keys, seqs)
	if err != nil {
		return nil, err
	}
	var ref, status string
	var archived bool
	_, err = pgx.ForEachRow(rows, []any{&ref, &status, &archived}, func() error {
		out[ref] = NoteRef{Status: Status(status), Archived: archived}
		return nil
	})
	return out, err
}
