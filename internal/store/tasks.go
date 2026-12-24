package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

const (
	maxTitleLen = 200
	// maxBodyLen keeps a description well below the 1 MB that PostgreSQL allows for the
	// search vector, which holds each word up to two times.
	maxBodyLen = 50_000
)

// taskSelect gives every task column but the body, with its project and checklist counts.
const taskSelect = `
SELECT t.id, t.project_id, t.seq, t.title, t.type::text, t.status::text, t.flagged,
       t.created_at, t.updated_at, t.done_at, t.archived_at,
       p.key, p.name, p.color, p.archived_at IS NOT NULL,
       coalesce(c.done, 0), coalesce(c.total, 0)
FROM tasks t
JOIN projects p ON p.id = t.project_id
LEFT JOIN LATERAL (
  SELECT count(*) FILTER (WHERE ci.done) AS done, count(*) AS total
  FROM checklist_items ci WHERE ci.task_id = t.id
) c ON true`

// visible is true for the tasks that show on the main screens.
const visible = `t.archived_at IS NULL AND p.archived_at IS NULL`

func scanTask(row pgx.CollectableRow) (Task, error) {
	var t Task
	var typ, status string
	err := row.Scan(&t.ID, &t.ProjectID, &t.Seq, &t.Title, &typ, &status, &t.Flagged,
		&t.CreatedAt, &t.UpdatedAt, &t.DoneAt, &t.ArchivedAt,
		&t.ProjectKey, &t.ProjectName, &t.ProjectColor, &t.ProjectArchived,
		&t.ChecksDone, &t.ChecksTotal)
	t.Type, t.Status = Type(typ), Status(status)
	return t, err
}

func (s *Store) tasks(ctx context.Context, where string, args ...any) ([]Task, error) {
	rows, _ := s.pool.Query(ctx, taskSelect+" WHERE "+where, args...)
	return pgx.CollectRows(rows, scanTask)
}

// Now gives the tasks in Doing, and the other open tasks with a flag, from all projects.
// A task in Doing with a flag shows in Doing only. A done task does not show, flag or not.
func (s *Store) Now(ctx context.Context) (doing, flagged []Task, err error) {
	all, err := s.tasks(ctx, visible+` AND (t.status = 'doing' OR (t.flagged AND t.status <> 'done'))
		ORDER BY p.id, t.seq DESC`)
	for _, t := range all {
		if t.Status == StatusDoing {
			doing = append(doing, t)
		} else {
			flagged = append(flagged, t)
		}
	}
	return doing, flagged, err
}

// Inbox gives the tasks with the Inbox status from all projects, in the order of the sidebar.
func (s *Store) Inbox(ctx context.Context) ([]Task, error) {
	return s.tasks(ctx, visible+` AND t.status = 'inbox' ORDER BY p.id, t.seq DESC`)
}

// ViewCounts gives the numbers that the sidebar shows next to Inbox, Now and Archive.
// The Archive number is the rows of the Archive screen: the archived projects, and the
// tasks that the user archived alone in projects that are not archived.
func (s *Store) ViewCounts(ctx context.Context) (inbox, now, archive int, err error) {
	err = s.pool.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE `+visible+` AND t.status = 'inbox'),
		       count(*) FILTER (WHERE `+visible+` AND (t.status = 'doing' OR (t.flagged AND t.status <> 'done'))),
		       count(*) FILTER (WHERE t.archived_at IS NOT NULL AND p.archived_at IS NULL)
		         + (SELECT count(*) FROM projects WHERE archived_at IS NOT NULL)
		FROM tasks t JOIN projects p ON p.id = t.project_id`).Scan(&inbox, &now, &archive)
	return inbox, now, archive, err
}

// ProjectTasks gives the tasks of one project that the user did not archive alone.
// The newest task is first; done tasks are last, the most recently done first.
func (s *Store) ProjectTasks(ctx context.Context, projectID int64, withDone bool) ([]Task, error) {
	return s.tasks(ctx, `t.project_id = $1 AND t.archived_at IS NULL AND ($2 OR t.status <> 'done')
		ORDER BY t.status = 'done', t.done_at DESC NULLS LAST, t.seq DESC`, projectID, withDone)
}

// DoneTasks gives the done tasks of one project that the user did not archive alone,
// the most recently done first. limit 0 gives all of them.
func (s *Store) DoneTasks(ctx context.Context, projectID int64, limit int) ([]Task, error) {
	var n any // NULL: LIMIT NULL is no limit
	if limit > 0 {
		n = limit
	}
	return s.tasks(ctx, `t.project_id = $1 AND t.archived_at IS NULL AND t.status = 'done'
		ORDER BY t.done_at DESC NULLS LAST, t.seq DESC LIMIT $2`, projectID, n)
}

// ArchivedTasks gives the tasks that the user archived alone, the most recent first.
// The tasks of an archived project show with the project, so they are not here.
func (s *Store) ArchivedTasks(ctx context.Context) ([]Task, error) {
	return s.tasks(ctx, `t.archived_at IS NOT NULL AND p.archived_at IS NULL ORDER BY t.archived_at DESC, t.id DESC`)
}

const checklistSelect = `SELECT id, text, done FROM checklist_items WHERE task_id = $1 ORDER BY position, id`

// GetTask finds a task by its ID, for example NL-14, with its body, checklist and images.
func (s *Store) GetTask(ctx context.Context, ref string) (Task, error) {
	key, seq, ok := ParseRef(ref)
	if !ok {
		return Task{}, ErrNotFound
	}
	return s.getTask(ctx, `p.key = $1 AND t.seq = $2`, key, seq)
}

// GetTaskByID gives a task by its lasting ID, which stays when the task moves.
func (s *Store) GetTaskByID(ctx context.Context, id int64) (Task, error) {
	return s.getTask(ctx, `t.id = $1`, id)
}

func (s *Store) getTask(ctx context.Context, where string, args ...any) (Task, error) {
	rows, _ := s.pool.Query(ctx, taskSelect+` WHERE `+where, args...)
	t, err := pgx.CollectExactlyOneRow(rows, scanTask)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, ErrNotFound
	}
	if err != nil {
		return t, err
	}
	if err := s.pool.QueryRow(ctx, `SELECT body FROM tasks WHERE id = $1`, t.ID).Scan(&t.Body); err != nil {
		return t, err
	}
	rows, _ = s.pool.Query(ctx, checklistSelect, t.ID)
	if t.Checklist, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ChecklistItem]); err != nil {
		return t, err
	}
	rows, _ = s.pool.Query(ctx, imageSelect, t.ID)
	t.Images, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Image])
	return t, err
}

func checkTitle(title string) (string, error) {
	title = strings.Join(strings.Fields(title), " ")
	if title == "" {
		return "", invalid("title", "Give the task a title.")
	}
	if utf8.RuneCountInString(title) > maxTitleLen {
		return "", invalid("title", "A title has %d characters or fewer.", maxTitleLen)
	}
	return title, nil
}

// CreateTask adds a task to the Inbox of a project. The task gets the next
// number of the project in the same statement that increases it, so two tasks cannot
// get one number.
func (s *Store) CreateTask(ctx context.Context, projectID int64, title string, typ Type) (Task, error) {
	var ref string
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		ref, err = insertTask(ctx, tx, projectID, title, typ)
		return err
	})
	if err != nil {
		return Task{}, err
	}
	return s.GetTask(ctx, ref)
}

// insertTask adds a task to the Inbox of a project in tx, and gives its ID.
func insertTask(ctx context.Context, tx pgx.Tx, projectID int64, title string, typ Type) (string, error) {
	title, err := checkTitle(title)
	if err != nil {
		return "", err
	}
	if typ == "" {
		typ = TypeFeature
	}
	if !typ.Valid() {
		return "", invalid("type", "Pick a type.")
	}
	var key string
	var seq int
	err = tx.QueryRow(ctx, `UPDATE projects SET next_seq = next_seq + 1
		WHERE id = $1 AND archived_at IS NULL RETURNING next_seq - 1, key`, projectID).Scan(&seq, &key)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", invalid("project", "Pick a project that is not archived.")
	}
	if err != nil {
		return "", err
	}
	_, err = tx.Exec(ctx, `INSERT INTO tasks (project_id, seq, title, type) VALUES ($1, $2, $3, $4::task_type)`,
		projectID, seq, title, string(typ))
	return Task{ProjectKey: key, Seq: seq}.Ref(), err
}

// exec runs a change to one task and gives ErrNotFound if there is no such task.
func (s *Store) exec(ctx context.Context, sql string, args ...any) error {
	tag, err := s.pool.Exec(ctx, sql, args...)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// SetStatus changes the status. A task that becomes done records when; a task that
// leaves Done loses that date.
func (s *Store) SetStatus(ctx context.Context, taskID int64, status Status) error {
	if !status.Valid() {
		return invalid("status", "Pick a status.")
	}
	return s.exec(ctx, `UPDATE tasks SET status = $2::task_status, updated_at = now(),
		done_at = CASE WHEN $2 = 'done' THEN CASE WHEN status = 'done' THEN done_at ELSE now() END END
		WHERE id = $1`, taskID, string(status))
}

// SetType changes the type.
func (s *Store) SetType(ctx context.Context, taskID int64, typ Type) error {
	if !typ.Valid() {
		return invalid("type", "Pick a type.")
	}
	return s.exec(ctx, `UPDATE tasks SET type = $2::task_type, updated_at = now() WHERE id = $1`, taskID, string(typ))
}

// MoveTask moves the task to a different project, and gives its new ID: the next number
// of that project. The status, the flag and all the rest stay. The old ID no longer
// finds the task, and its number is not used again.
func (s *Store) MoveTask(ctx context.Context, taskID, projectID int64) (string, error) {
	var ref string
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var key string
		var seq int
		err := tx.QueryRow(ctx, `UPDATE projects SET next_seq = next_seq + 1
			WHERE id = $1 AND archived_at IS NULL RETURNING next_seq - 1, key`, projectID).Scan(&seq, &key)
		if errors.Is(err, pgx.ErrNoRows) {
			return invalid("project", "Pick a project that is not archived.")
		}
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE tasks SET project_id = $2, seq = $3, updated_at = now() WHERE id = $1`, taskID, projectID, seq)
		if err == nil && tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		ref = Task{ProjectKey: key, Seq: seq}.Ref()
		return err
	})
	return ref, err
}

// SetFlag sets or removes the flag. The status does not change.
func (s *Store) SetFlag(ctx context.Context, taskID int64, flagged bool) error {
	return s.exec(ctx, `UPDATE tasks SET flagged = $2, updated_at = now() WHERE id = $1`, taskID, flagged)
}

// ArchiveTask moves the task out of the main screens. Its status does not change.
func (s *Store) ArchiveTask(ctx context.Context, taskID int64) error {
	return s.exec(ctx, `UPDATE tasks SET archived_at = coalesce(archived_at, now()) WHERE id = $1`, taskID)
}

// RestoreTask puts the task back in its project, with the status that it had.
func (s *Store) RestoreTask(ctx context.Context, taskID int64) error {
	return s.exec(ctx, `UPDATE tasks SET archived_at = NULL WHERE id = $1`, taskID)
}

// SetCheck marks one checklist step as done or not done.
func (s *Store) SetCheck(ctx context.Context, taskID, itemID int64, done bool) error {
	return s.exec(ctx, `UPDATE checklist_items SET done = $3 WHERE id = $2 AND task_id = $1`, taskID, itemID, done)
}

// Step is a checklist step as the edit form sends it. ID is 0 for a new step.
type Step struct {
	ID   int64
	Text string
}

// ErrTaskChanged means that the title, the description or the steps of a task changed
// after the edit form that sent a change loaded.
var ErrTaskChanged = errors.New("This task changed after you opened it to edit, so your changes are not saved.")

// EditVersion names the parts of a task that the edit form holds: the title, the
// description, and the steps. The form sends it back, so that it does not overwrite a
// newer change, for example one by a coding agent. The status, the type, the flag, the
// done steps and the images are not in it, because saving the form keeps them. The task must come
// from GetTask, which reads all of these parts.
func (t Task) EditVersion() string {
	h := sha256.New()
	fmt.Fprintf(h, "%q %q", t.Title, t.Body)
	for _, c := range t.Checklist {
		fmt.Fprintf(h, " %d %q", c.ID, c.Text)
	}
	return hex.EncodeToString(h.Sum(nil)[:16])
}

// checkEditVersion locks the task and gives ErrTaskChanged if version is not its version now.
func checkEditVersion(ctx context.Context, tx pgx.Tx, taskID int64, version string) error {
	var t Task
	err := tx.QueryRow(ctx, `SELECT title, body FROM tasks WHERE id = $1 FOR UPDATE`, taskID).Scan(&t.Title, &t.Body)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	rows, _ := tx.Query(ctx, checklistSelect, taskID)
	if t.Checklist, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ChecklistItem]); err != nil {
		return err
	}
	if t.EditVersion() != version {
		return ErrTaskChanged
	}
	return nil
}

// UpdateTask saves the edit form: the title, the description, and the checklist.
// Steps keep their done state; empty steps are dropped; missing steps are removed.
// version is the EditVersion of the task that the form showed; if the task changed after
// it, UpdateTask changes nothing and gives ErrTaskChanged.
func (s *Store) UpdateTask(ctx context.Context, taskID int64, version, title, body string, steps []Step) error {
	title, err := checkTitle(title)
	if err != nil {
		return err
	}
	body = strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n"))
	if utf8.RuneCountInString(body) > maxBodyLen {
		return invalid("body", "A description has %d characters or fewer.", maxBodyLen)
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := checkEditVersion(ctx, tx, taskID, version); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE tasks SET title = $2, body = $3, updated_at = now() WHERE id = $1`, taskID, title, body); err != nil {
			return err
		}
		// Not nil: pgx sends a nil slice as NULL, and NOT (id = ANY(NULL)) matches no row.
		keep := []int64{}
		for _, st := range steps {
			if st.ID > 0 && strings.TrimSpace(st.Text) != "" {
				keep = append(keep, st.ID)
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM checklist_items WHERE task_id = $1 AND NOT (id = ANY($2))`, taskID, keep); err != nil {
			return err
		}
		pos := 0
		for _, st := range steps {
			text := strings.Join(strings.Fields(st.Text), " ")
			if text == "" {
				continue
			}
			pos++
			if st.ID > 0 {
				_, err = tx.Exec(ctx, `UPDATE checklist_items SET text = $3, position = $4 WHERE id = $2 AND task_id = $1`,
					taskID, st.ID, text, pos)
			} else {
				_, err = tx.Exec(ctx, `INSERT INTO checklist_items (task_id, position, text) VALUES ($1, $2, $3)`,
					taskID, pos, text)
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
}
