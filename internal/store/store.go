// Package store keeps Docket's projects, tasks and checklists in PostgreSQL.
package store

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Store is the data layer. It is safe for concurrent use.
type Store struct {
	pool *pgxpool.Pool
}

// Open connects to the database at url and checks the connection.
func Open(ctx context.Context, url string) (*Store, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("connect: %w", err)
	}
	return &Store{pool: pool}, nil
}

// Close closes all connections.
func (s *Store) Close() { s.pool.Close() }

// migrateLock is the advisory lock that Migrate holds while it changes the schema.
const migrateLock = 4207110

// Migrate applies the schema changes in migrations/ that the database does not have yet.
// It holds an advisory lock for the whole run, from before it creates schema_migrations,
// so two binaries that start at the same time wait for each other. Each file runs in
// its own transaction.
func (s *Store) Migrate(ctx context.Context) error {
	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(names)

	// A session lock belongs to one connection, so every statement goes through conn.
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, migrateLock); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	defer func() {
		// The caller's context may be done by now; the lock must still go.
		if _, err := conn.Exec(context.Background(), `SELECT pg_advisory_unlock($1)`, migrateLock); err != nil {
			// The lock ends with the session, so drop the connection rather than return it to the pool.
			conn.Conn().Close(context.Background())
		}
	}()

	if _, err := conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version    text PRIMARY KEY,
		applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	for _, name := range names {
		version := strings.TrimSuffix(strings.TrimPrefix(name, "migrations/"), ".sql")
		sql, err := migrations.ReadFile(name)
		if err != nil {
			return err
		}
		err = pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
			var done bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = $1)`, version).Scan(&done); err != nil {
				return err
			}
			if done {
				return nil
			}
			if _, err := tx.Exec(ctx, string(sql)); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES ($1)`, version)
			return err
		})
		if err != nil {
			return fmt.Errorf("migrate %s: %w", version, err)
		}
	}
	return nil
}

// ErrNotFound means that no project or task has the given key or ID.
var ErrNotFound = errors.New("not found")

// ValidationError is a problem with the user's input. Msg is a sentence for the user.
type ValidationError struct {
	Field string
	Msg   string
}

func (e *ValidationError) Error() string { return e.Msg }

func invalid(field, format string, args ...any) error {
	return &ValidationError{Field: field, Msg: fmt.Sprintf(format, args...)}
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// Status is the state of a task.
type Status string

const (
	StatusInbox Status = "inbox"
	StatusTodo  Status = "todo"
	StatusDoing Status = "doing"
	StatusDone  Status = "done"
)

// Statuses are in the usual order of a task's path.
var Statuses = []Status{StatusInbox, StatusTodo, StatusDoing, StatusDone}

func (s Status) Valid() bool {
	switch s {
	case StatusInbox, StatusTodo, StatusDoing, StatusDone:
		return true
	}
	return false
}

func (s Status) Label() string {
	switch s {
	case StatusInbox:
		return "Inbox"
	case StatusTodo:
		return "To do"
	case StatusDoing:
		return "Doing"
	case StatusDone:
		return "Done"
	}
	return string(s)
}

// Type is the kind of work in a task.
type Type string

const (
	TypeFeature     Type = "feature"
	TypeEnhancement Type = "enhancement"
	TypeBugfix      Type = "bugfix"
)

var Types = []Type{TypeFeature, TypeEnhancement, TypeBugfix}

func (t Type) Valid() bool {
	switch t {
	case TypeFeature, TypeEnhancement, TypeBugfix:
		return true
	}
	return false
}

func (t Type) Label() string {
	switch t {
	case TypeFeature:
		return "Feature"
	case TypeEnhancement:
		return "Enhancement"
	case TypeBugfix:
		return "Bug fix"
	}
	return string(t)
}

// LabelClass is the bevel.css label class for the type.
func (t Type) LabelClass() string {
	switch t {
	case TypeEnhancement:
		return "label-success"
	case TypeBugfix:
		return "label-important"
	}
	return "label-info"
}

// Color is one of the eight project colors.
type Color struct {
	Name string
	Hex  string
}

// Colors are the project colors, in the order the dialog shows them.
var Colors = []Color{
	{"Amber", "#E9B83A"},
	{"Coral", "#F0896A"},
	{"Pink", "#E57AA8"},
	{"Violet", "#A98BE0"},
	{"Blue", "#5F9FF0"},
	{"Teal", "#4FB8B0"},
	{"Green", "#6CC08B"},
	{"Stone", "#A89F90"},
}

func validColor(hex string) bool {
	for _, c := range Colors {
		if strings.EqualFold(c.Hex, hex) {
			return true
		}
	}
	return false
}

var keyPattern = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,3}$`)

// NormalizeKey trims a project key and puts it in capitals.
func NormalizeKey(key string) string { return strings.ToUpper(strings.TrimSpace(key)) }

func checkKey(key string) error {
	if key == "" {
		return invalid("key", "Give the project a key.")
	}
	if !keyPattern.MatchString(key) {
		return invalid("key", "A key has 2 to 4 letters or digits, and starts with a letter.")
	}
	return nil
}

var refPattern = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9]{1,3})-([1-9][0-9]{0,8})$`)

// ParseRef splits a task ID such as NL-14 into the project key and the number.
func ParseRef(ref string) (key string, seq int, ok bool) {
	m := refPattern.FindStringSubmatch(ref)
	if m == nil {
		return "", 0, false
	}
	seq, err := strconv.Atoi(m[2])
	if err != nil {
		return "", 0, false
	}
	return strings.ToUpper(m[1]), seq, true
}

// Project is a group of tasks.
type Project struct {
	ID         int64
	Key        string
	Name       string
	Color      string
	NextSeq    int
	ArchivedAt *time.Time

	// Counts of the tasks that the user did not archive alone.
	Open int
	Done int
}

// HasTasks tells if the project ever had a task. After its first task, the key is locked.
func (p Project) HasTasks() bool { return p.NextSeq > 1 }

func (p Project) Archived() bool { return p.ArchivedAt != nil }

// Total is the number of tasks that the user did not archive alone.
func (p Project) Total() int { return p.Open + p.Done }

// Progress is the share of done tasks, from 0 to 100.
func (p Project) Progress() int {
	if p.Total() == 0 {
		return 0
	}
	return p.Done * 100 / p.Total()
}

// Task is one item of work.
type Task struct {
	ID         int64
	ProjectID  int64
	Seq        int
	Title      string
	Body       string // only GetTask fills it
	Type       Type
	Status     Status
	Flagged    bool
	CreatedAt  time.Time
	UpdatedAt  time.Time
	DoneAt     *time.Time
	ArchivedAt *time.Time

	ProjectKey      string
	ProjectName     string
	ProjectColor    string
	ProjectArchived bool

	ChecksDone  int
	ChecksTotal int

	Checklist []ChecklistItem // only GetTask fills it
	Images    []Image         // only GetTask fills it
}

// Ref is the task ID, for example NL-14.
func (t Task) Ref() string { return fmt.Sprintf("%s-%d", t.ProjectKey, t.Seq) }

func (t Task) Archived() bool { return t.ArchivedAt != nil }

// ChecklistItem is one step in a task's checklist.
type ChecklistItem struct {
	ID   int64
	Text string
	Done bool
}
