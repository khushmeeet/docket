package store

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

const maxNameLen = 60

// projectSelect counts only the tasks that the user did not archive alone.
const projectSelect = `
SELECT p.id, p.key, p.name, p.color, p.next_seq, p.archived_at,
       count(t.id) FILTER (WHERE t.status <> 'done'),
       count(t.id) FILTER (WHERE t.status = 'done')
FROM projects p
LEFT JOIN tasks t ON t.project_id = p.id AND t.archived_at IS NULL`

func scanProject(row pgx.CollectableRow) (Project, error) {
	var p Project
	err := row.Scan(&p.ID, &p.Key, &p.Name, &p.Color, &p.NextSeq, &p.ArchivedAt, &p.Open, &p.Done)
	return p, err
}

// Projects gives the projects that are not archived, in the order the user made them.
func (s *Store) Projects(ctx context.Context) ([]Project, error) {
	rows, _ := s.pool.Query(ctx, projectSelect+`
		WHERE p.archived_at IS NULL GROUP BY p.id ORDER BY p.id`)
	return pgx.CollectRows(rows, scanProject)
}

// ArchivedProjects gives the archived projects, the most recent first.
func (s *Store) ArchivedProjects(ctx context.Context) ([]Project, error) {
	rows, _ := s.pool.Query(ctx, projectSelect+`
		WHERE p.archived_at IS NOT NULL GROUP BY p.id ORDER BY p.archived_at DESC, p.id DESC`)
	return pgx.CollectRows(rows, scanProject)
}

// AllProjects gives all projects, also the archived ones. Their keys stay in use.
func (s *Store) AllProjects(ctx context.Context) ([]Project, error) {
	rows, _ := s.pool.Query(ctx, projectSelect+` GROUP BY p.id ORDER BY p.id`)
	return pgx.CollectRows(rows, scanProject)
}

// ProjectByKey finds a project, archived or not, by its key. Capitals do not matter.
func (s *Store) ProjectByKey(ctx context.Context, key string) (Project, error) {
	rows, _ := s.pool.Query(ctx, projectSelect+` WHERE p.key = $1 GROUP BY p.id`, NormalizeKey(key))
	p, err := pgx.CollectExactlyOneRow(rows, scanProject)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, ErrNotFound
	}
	return p, err
}

func checkName(name string) error {
	if name == "" {
		return invalid("name", "Give the project a name.")
	}
	if utf8.RuneCountInString(name) > maxNameLen {
		return invalid("name", "A name has %d characters or fewer.", maxNameLen)
	}
	return nil
}

func (s *Store) keyInUse(ctx context.Context, key string, exceptID int64) error {
	var name string
	var archived bool
	err := s.pool.QueryRow(ctx, `SELECT name, archived_at IS NOT NULL FROM projects WHERE key = $1 AND id <> $2`,
		key, exceptID).Scan(&name, &archived)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if archived {
		return invalid("key", "%s is in use by %s, which is archived.", key, name)
	}
	return invalid("key", "%s is in use by %s.", key, name)
}

// CreateProject makes a project and its empty Notes page.
func (s *Store) CreateProject(ctx context.Context, name, key, color string) (Project, error) {
	name, key = strings.TrimSpace(name), NormalizeKey(key)
	if err := checkName(name); err != nil {
		return Project{}, err
	}
	if err := checkKey(key); err != nil {
		return Project{}, err
	}
	if !validColor(color) {
		return Project{}, invalid("color", "Pick one of the eight colors.")
	}
	if err := s.keyInUse(ctx, key, 0); err != nil {
		return Project{}, err
	}
	p := Project{Key: key, Name: name, Color: strings.ToUpper(color), NextSeq: 1}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO projects (key, name, color) VALUES ($1, $2, $3) RETURNING id`,
			p.Key, p.Name, p.Color).Scan(&p.ID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO notes (project_id) VALUES ($1)`, p.ID)
		return err
	})
	if isUniqueViolation(err) {
		return Project{}, invalid("key", "%s is in use by a different project.", key)
	}
	return p, err
}

// NextColor gives the color for a new project: the first of Colors that no project in
// the sidebar has, or when all are in use, the next one in turn.
func (s *Store) NextColor(ctx context.Context) (string, error) {
	rows, _ := s.pool.Query(ctx, `SELECT upper(color) FROM projects WHERE archived_at IS NULL`)
	used, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return "", err
	}
	for _, c := range Colors {
		if !slices.Contains(used, strings.ToUpper(c.Hex)) {
			return c.Hex, nil
		}
	}
	return Colors[len(used)%len(Colors)].Hex, nil
}

// UpdateProject changes the name and the color. The key changes only while the
// project has had no task, so that task IDs and links in notes stay correct.
func (s *Store) UpdateProject(ctx context.Context, id int64, name, key, color string) (Project, error) {
	name, key = strings.TrimSpace(name), NormalizeKey(key)
	if err := checkName(name); err != nil {
		return Project{}, err
	}
	if !validColor(color) {
		return Project{}, invalid("color", "Pick one of the eight colors.")
	}
	var cur Project
	if err := s.pool.QueryRow(ctx, `SELECT key, next_seq FROM projects WHERE id = $1`, id).Scan(&cur.Key, &cur.NextSeq); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Project{}, ErrNotFound
		}
		return Project{}, err
	}
	if key == "" {
		key = cur.Key
	}
	if key != cur.Key {
		if cur.HasTasks() {
			return Project{}, invalid("key", "The key is locked, because the project has tasks.")
		}
		if err := checkKey(key); err != nil {
			return Project{}, err
		}
		if err := s.keyInUse(ctx, key, id); err != nil {
			return Project{}, err
		}
	}
	// next_seq = 1 in the WHERE clause closes the race with a task that is made at the same time.
	tag, err := s.pool.Exec(ctx, `UPDATE projects SET name = $2, color = $3, key = $4
		WHERE id = $1 AND (key = $4 OR next_seq = 1)`, id, name, strings.ToUpper(color), key)
	if isUniqueViolation(err) {
		return Project{}, invalid("key", "%s is in use by a different project.", key)
	}
	if err != nil {
		return Project{}, err
	}
	if tag.RowsAffected() == 0 {
		return Project{}, invalid("key", "The key is locked, because the project has tasks.")
	}
	return s.ProjectByKey(ctx, key)
}

// ArchiveProject sets the archive date on the project only. Its tasks go out of
// the main screens with it, and keep their own archive dates.
func (s *Store) ArchiveProject(ctx context.Context, id int64) error {
	return s.setProjectArchived(ctx, id, true)
}

// RestoreProject puts the project back. Tasks that the user archived alone stay archived.
func (s *Store) RestoreProject(ctx context.Context, id int64) error {
	return s.setProjectArchived(ctx, id, false)
}

func (s *Store) setProjectArchived(ctx context.Context, id int64, archived bool) error {
	tag, err := s.pool.Exec(ctx, `UPDATE projects
		SET archived_at = CASE WHEN $2 THEN coalesce(archived_at, now()) END WHERE id = $1`, id, archived)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}
