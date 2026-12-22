package store

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// The edit form of the web pages sends the whole task. The API sends only what changes,
// so that an agent and a person who work on one task do not overwrite each other's parts.

// The callers of the API see no menu, so these errors name the choices.
var (
	errType   = invalid("type", "Pick a type: feature, enhancement or bugfix.")
	errStatus = invalid("status", "Pick a status: inbox, todo, doing or done.")
)

// NewTask is a task to make, with all its parts. Only the title is necessary.
type NewTask struct {
	Title   string
	Type    Type   // "" for a feature
	Status  Status // "" for Inbox
	Flagged bool
	Body    string
	Steps   []string
}

// TaskChange is a change to some parts of a task. A nil part stays as it is.
type TaskChange struct {
	Title      *string
	Type       *Type
	Status     *Status
	Flagged    *bool
	Body       *string
	AppendBody string // goes below the description, after an empty line
	AddSteps   []string
	Steps      []StepChange
}

// StepChange is a change to one checklist step.
type StepChange struct {
	ID     int64
	Text   *string
	Done   *bool
	Remove bool
}

// AddTask makes a task with all its parts, or nothing if a part is refused.
func (s *Store) AddTask(ctx context.Context, projectID int64, n NewTask) (Task, error) {
	var ref string
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := checkText("title", n.Title); err != nil {
			return err
		}
		if n.Type != "" && !n.Type.Valid() {
			return errType
		}
		var err error
		if ref, err = insertTask(ctx, tx, projectID, n.Title, n.Type); err != nil {
			return err
		}
		c := TaskChange{Flagged: &n.Flagged, Body: &n.Body, AddSteps: n.Steps}
		if n.Status != "" {
			c.Status = &n.Status
		}
		_, seq, _ := ParseRef(ref)
		var id int64
		if err := tx.QueryRow(ctx, `SELECT id FROM tasks WHERE project_id = $1 AND seq = $2`, projectID, seq).Scan(&id); err != nil {
			return err
		}
		return changeTask(ctx, tx, id, c)
	})
	if err != nil {
		return Task{}, err
	}
	return s.GetTask(ctx, ref)
}

// ChangeTask changes some parts of a task: all the parts of c, or nothing if one is refused.
func (s *Store) ChangeTask(ctx context.Context, taskID int64, c TaskChange) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return changeTask(ctx, tx, taskID, c) })
}

func changeTask(ctx context.Context, tx pgx.Tx, id int64, c TaskChange) error {
	var title, body string
	err := tx.QueryRow(ctx, `SELECT title, body FROM tasks WHERE id = $1 FOR UPDATE`, id).Scan(&title, &body)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if c.Title != nil {
		if err := checkText("title", *c.Title); err != nil {
			return err
		}
		if title, err = checkTitle(*c.Title); err != nil {
			return err
		}
	}
	if c.Body != nil || c.AppendBody != "" {
		if c.Body != nil {
			body = *c.Body
		}
		if c.AppendBody != "" {
			body = strings.TrimRight(body, " \t\r\n") + "\n\n" + strings.Trim(c.AppendBody, "\r\n")
		}
		body = strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n"))
		if err := checkText("body", body); err != nil {
			return err
		}
		if utf8.RuneCountInString(body) > maxBodyLen {
			return invalid("body", "A description has %d characters or fewer.", maxBodyLen)
		}
	}
	if c.Type != nil && !c.Type.Valid() {
		return errType
	}
	if c.Status != nil && !c.Status.Valid() {
		return errStatus
	}
	if _, err := tx.Exec(ctx, `UPDATE tasks SET title = $2, body = $3, updated_at = now(),
		type = coalesce($4::text::task_type, type),
		status = coalesce($5::text::task_status, status),
		flagged = coalesce($6, flagged),
		done_at = CASE WHEN $5::text IS NULL THEN done_at
		               WHEN $5::text = 'done' THEN CASE WHEN status = 'done' THEN done_at ELSE now() END END
		WHERE id = $1`, id, title, body, (*string)(c.Type), (*string)(c.Status), c.Flagged); err != nil {
		return err
	}
	return changeSteps(ctx, tx, id, c)
}

func changeSteps(ctx context.Context, tx pgx.Tx, taskID int64, c TaskChange) error {
	for _, st := range c.Steps {
		var sql string
		args := []any{st.ID, taskID}
		if st.Remove {
			sql = `DELETE FROM checklist_items WHERE id = $1 AND task_id = $2`
		} else {
			if st.Text != nil {
				text, err := checkStep(*st.Text)
				if err != nil {
					return err
				}
				st.Text = &text
			}
			sql = `UPDATE checklist_items SET text = coalesce($3, text), done = coalesce($4, done) WHERE id = $1 AND task_id = $2`
			args = append(args, st.Text, st.Done)
		}
		tag, err := tx.Exec(ctx, sql, args...)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return invalid("steps", "The checklist changed: that step is no longer there. Read the task again.")
		}
	}
	for _, text := range c.AddSteps {
		text, err := checkStep(text)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO checklist_items (task_id, position, text)
			SELECT $1, coalesce(max(position), 0) + 1, $2 FROM checklist_items WHERE task_id = $1`, taskID, text); err != nil {
			return err
		}
	}
	return nil
}

func checkStep(text string) (string, error) {
	if err := checkText("steps", text); err != nil {
		return "", err
	}
	if text = strings.Join(strings.Fields(text), " "); text == "" {
		return "", invalid("steps", "Write what the step is.")
	}
	return text, nil
}

// checkText refuses text that PostgreSQL cannot keep.
func checkText(field, text string) error {
	if !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return invalid(field, "The text has characters that Docket cannot keep.")
	}
	return nil
}

// TaskFilter picks tasks for ListTasks. An empty part picks all.
type TaskFilter struct {
	ProjectID int64 // 0 for all the projects that are not archived
	Statuses  []Status
	Type      Type
	Flagged   bool // only the tasks with a flag
}

// ListTasks gives tasks by project, in the order of the sidebar: Doing, To do, Inbox and
// then Done. Tasks that the user archived alone are not here.
func (s *Store) ListTasks(ctx context.Context, f TaskFilter) ([]Task, error) {
	statuses := []string{} // not nil, which pgx sends as NULL
	for _, st := range f.Statuses {
		if !st.Valid() {
			return nil, errStatus
		}
		statuses = append(statuses, string(st))
	}
	if f.Type != "" && !f.Type.Valid() {
		return nil, errType
	}
	return s.tasks(ctx, `t.archived_at IS NULL
		AND (t.project_id = $1 OR ($1 = 0 AND p.archived_at IS NULL))
		AND (cardinality($2::text[]) = 0 OR t.status::text = ANY($2))
		AND ($3 = '' OR t.type::text = $3)
		AND (NOT $4 OR t.flagged)
		ORDER BY p.id, t.status = 'done', t.status DESC, t.done_at DESC NULLS LAST, t.seq DESC`,
		f.ProjectID, statuses, string(f.Type), f.Flagged)
}

// MakeTasks makes a task from each of the lines of the notes, as MakeTask does, and
// gives their IDs. If one of them cannot be made, it makes none.
func (s *Store) MakeTasks(ctx context.Context, projectID int64, lines []int, version int64) ([]string, error) {
	if len(lines) == 0 {
		return nil, invalid("lines", "Pick a line of the notes.")
	}
	var refs []string
	err := s.changeNotes(ctx, projectID, version, func(tx pgx.Tx, body string) (string, error) {
		// A task ID goes at the end of its line, so the other line numbers stay correct.
		for _, n := range lines {
			var ref string
			var err error
			if body, ref, err = makeTask(ctx, tx, projectID, body, n); err != nil {
				return "", err
			}
			refs = append(refs, ref)
		}
		return body, nil
	})
	if err != nil {
		return nil, err
	}
	return refs, nil
}
