package store

import (
	"context"
	"errors"
	"os"
	"slices"
	"sort"
	"sync"
	"testing"
)

// testStore gives a store on an empty database. The tests need a real PostgreSQL:
// set DOCKET_TEST_DATABASE_URL to a database that the tests can wipe.
func testStore(t *testing.T) *Store {
	t.Helper()
	url := os.Getenv("DOCKET_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("DOCKET_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	s, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if _, err := s.pool.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
		t.Fatal(err)
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	return s
}

func mustProject(t *testing.T, s *Store, name, key string) Project {
	t.Helper()
	p, err := s.CreateProject(context.Background(), name, key, "#E9B83A")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func mustTask(t *testing.T, s *Store, p Project, title string) Task {
	t.Helper()
	task, err := s.CreateTask(context.Background(), p.ID, title, "")
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func wantField(t *testing.T, err error, field string) {
	t.Helper()
	var v *ValidationError
	if !errors.As(err, &v) || v.Field != field {
		t.Fatalf("want a validation error on %s, got %v", field, err)
	}
}

func TestMigrateTwice(t *testing.T) {
	s := testStore(t)
	if err := s.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// Two binaries that start together on a fresh database both get through Migrate.
func TestMigrateAtTheSameTime(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	if _, err := s.pool.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
		t.Fatal(err)
	}
	// One store each, as separate binaries have, all started at once.
	stores := make([]*Store, 8)
	for i := range stores {
		st, err := Open(ctx, os.Getenv("DOCKET_TEST_DATABASE_URL"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(st.Close)
		stores[i] = st
	}
	var wg sync.WaitGroup
	start := make(chan struct{})
	errs := make([]error, len(stores))
	for i, st := range stores {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs[i] = st.Migrate(ctx)
		}()
	}
	close(start)
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestTaskNumbersAreUnique(t *testing.T) {
	s := testStore(t)
	p := mustProject(t, s, "Nightlight", "nl")
	const n = 25
	var wg sync.WaitGroup
	seqs := make([]int, n)
	errs := make([]error, n)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			task, err := s.CreateTask(context.Background(), p.ID, "task", "")
			seqs[i], errs[i] = task.Seq, err
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	sort.Ints(seqs)
	for i, seq := range seqs {
		if seq != i+1 {
			t.Fatalf("numbers are %v, want 1 to %d", seqs, n)
		}
	}
}

func TestNewTaskDefaults(t *testing.T) {
	s := testStore(t)
	p := mustProject(t, s, "hearth", "HR")
	task := mustTask(t, s, p, "  fix   log tailing ")
	if task.Ref() != "HR-1" || task.Title != "fix log tailing" || task.Status != StatusInbox || task.Type != TypeFeature || task.Flagged {
		t.Fatalf("got %+v", task)
	}
	_, err := s.CreateTask(context.Background(), p.ID, "   ", "")
	wantField(t, err, "title")
}

func TestProjectKeys(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	p := mustProject(t, s, "Nightlight", " nl ")
	if p.Key != "NL" {
		t.Fatalf("key %q, want NL", p.Key)
	}
	for _, bad := range []string{"N", "NIGHT", "1NL", "N-L"} {
		_, err := s.CreateProject(ctx, "x", bad, "#E9B83A")
		wantField(t, err, "key")
	}
	_, err := s.CreateProject(ctx, "Other", "nl", "#E9B83A")
	wantField(t, err, "key")
	_, err = s.CreateProject(ctx, "Other", "OT", "#123456")
	wantField(t, err, "color")

	// An archived project keeps its key.
	if err := s.ArchiveProject(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	_, err = s.CreateProject(ctx, "Other", "NL", "#E9B83A")
	wantField(t, err, "key")

	// The key changes until the first task, and then it is locked.
	q := mustProject(t, s, "Docket", "DK")
	if q, err = s.UpdateProject(ctx, q.ID, "Docket app", "dka", "#4FB8B0"); err != nil || q.Key != "DKA" || q.Name != "Docket app" {
		t.Fatalf("update: %+v, %v", q, err)
	}
	_, err = s.UpdateProject(ctx, q.ID, "Docket app", "NL", "#4FB8B0")
	wantField(t, err, "key")
	mustTask(t, s, q, "first")
	_, err = s.UpdateProject(ctx, q.ID, "Docket", "DK", "#4FB8B0")
	wantField(t, err, "key")
	if q, err = s.UpdateProject(ctx, q.ID, "Docket", "DKA", "#5F9FF0"); err != nil || q.Name != "Docket" || q.Color != "#5F9FF0" {
		t.Fatalf("update with the same key: %+v, %v", q, err)
	}
}

func TestStatusAndDoneDate(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	p := mustProject(t, s, "bevel.css", "BV")
	task := mustTask(t, s, p, "pressed state")
	if err := s.SetStatus(ctx, task.ID, StatusDone); err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetTask(ctx, "bv-1")
	if got.Status != StatusDone || got.DoneAt == nil {
		t.Fatalf("got %+v", got)
	}
	first := *got.DoneAt
	_ = s.SetStatus(ctx, task.ID, StatusDone)
	got, _ = s.GetTask(ctx, "BV-1")
	if !got.DoneAt.Equal(first) {
		t.Fatal("setting Done again changed the done date")
	}
	_ = s.SetStatus(ctx, task.ID, StatusTodo)
	got, _ = s.GetTask(ctx, "BV-1")
	if got.DoneAt != nil {
		t.Fatal("a task that leaves Done keeps its done date")
	}
	wantField(t, s.SetStatus(ctx, task.ID, "later"), "status")
	if err := s.SetStatus(ctx, 9999, StatusDone); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestNowInboxAndCounts(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	p := mustProject(t, s, "Nightlight", "NL")
	doing := mustTask(t, s, p, "doing")
	doingFlagged := mustTask(t, s, p, "doing and flagged")
	flagged := mustTask(t, s, p, "flagged")
	doneFlagged := mustTask(t, s, p, "done and flagged")
	mustTask(t, s, p, "inbox")
	_ = s.SetStatus(ctx, doing.ID, StatusDoing)
	_ = s.SetStatus(ctx, doingFlagged.ID, StatusDoing)
	_ = s.SetFlag(ctx, doingFlagged.ID, true)
	_ = s.SetStatus(ctx, flagged.ID, StatusTodo)
	_ = s.SetFlag(ctx, flagged.ID, true)
	_ = s.SetStatus(ctx, doneFlagged.ID, StatusDone)
	_ = s.SetFlag(ctx, doneFlagged.ID, true)

	d, f, err := s.Now(ctx)
	if err != nil || len(d) != 2 || len(f) != 1 || f[0].ID != flagged.ID {
		t.Fatalf("now: %d doing, %d flagged, %v", len(d), len(f), err)
	}
	inbox, now, err := s.ViewCounts(ctx)
	if err != nil || inbox != 1 || now != 3 {
		t.Fatalf("counts: inbox %d, now %d, %v", inbox, now, err)
	}
	in, _ := s.Inbox(ctx)
	if len(in) != 1 || in[0].Title != "inbox" {
		t.Fatalf("inbox: %+v", in)
	}
}

func TestArchiveAndRestore(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	p := mustProject(t, s, "xteink", "XT")
	alone := mustTask(t, s, p, "archived alone")
	mustTask(t, s, p, "stays")
	if err := s.ArchiveTask(ctx, alone.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.ArchiveProject(ctx, p.ID); err != nil {
		t.Fatal(err)
	}

	if in, _ := s.Inbox(ctx); len(in) != 0 {
		t.Fatalf("the tasks of an archived project show in the Inbox: %+v", in)
	}
	ap, _ := s.ArchivedProjects(ctx)
	if len(ap) != 1 || ap[0].Total() != 1 {
		t.Fatalf("archived projects: %+v", ap)
	}
	if at, _ := s.ArchivedTasks(ctx); len(at) != 0 {
		t.Fatalf("archived tasks of an archived project show alone: %+v", at)
	}
	if _, err := s.CreateTask(ctx, p.ID, "new", ""); err == nil {
		t.Fatal("made a task in an archived project")
	}

	if err := s.RestoreProject(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if in, _ := s.Inbox(ctx); len(in) != 1 || in[0].Title != "stays" {
		t.Fatalf("after restore, inbox: %+v", in)
	}
	at, _ := s.ArchivedTasks(ctx)
	if len(at) != 1 || at[0].ID != alone.ID {
		t.Fatalf("a task archived alone did not stay archived: %+v", at)
	}

	_ = s.SetStatus(ctx, alone.ID, StatusDoing)
	_ = s.RestoreTask(ctx, alone.ID)
	got, _ := s.GetTask(ctx, alone.Ref())
	if got.Archived() || got.Status != StatusDoing {
		t.Fatalf("restored task: %+v", got)
	}
}

func TestUpdateTaskChecklist(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	p := mustProject(t, s, "Nightlight", "NL")
	task := mustTask(t, s, p, "share link")
	err := s.UpdateTask(ctx, task.ID, "Shareable link", "Guests join.\r\n", []Step{{Text: "token"}, {Text: " "}, {Text: "join page"}, {Text: "expire"}})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetTask(ctx, task.Ref())
	if got.Title != "Shareable link" || got.Body != "Guests join." || len(got.Checklist) != 3 {
		t.Fatalf("got %+v", got)
	}
	token, join, expire := got.Checklist[0], got.Checklist[1], got.Checklist[2]
	_ = s.SetCheck(ctx, task.ID, join.ID, true)

	// Move expire first, rename join, drop token, add one.
	err = s.UpdateTask(ctx, task.ID, "Shareable link", "", []Step{{ID: expire.ID, Text: "expire"}, {ID: join.ID, Text: "join page for guests"}, {Text: "copy button"}})
	if err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetTask(ctx, task.Ref())
	want := []ChecklistItem{{expire.ID, "expire", false}, {join.ID, "join page for guests", true}}
	if len(got.Checklist) != 3 || got.Checklist[0] != want[0] || got.Checklist[1] != want[1] || got.Checklist[2].Text != "copy button" {
		t.Fatalf("checklist %+v", got.Checklist)
	}
	if got.ChecksDone != 1 || got.ChecksTotal != 3 {
		t.Fatalf("counts %d of %d", got.ChecksDone, got.ChecksTotal)
	}
	for _, it := range got.Checklist {
		if it.ID == token.ID {
			t.Fatal("removed step is still there")
		}
	}

	// Replace every step with a new one: no old step stays.
	if err := s.UpdateTask(ctx, task.ID, "Shareable link", "", []Step{{ID: expire.ID, Text: ""}, {Text: "invite"}}); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetTask(ctx, task.Ref())
	if len(got.Checklist) != 1 || got.Checklist[0].Text != "invite" {
		t.Fatalf("after replacing all steps: %+v", got.Checklist)
	}

	// Clear the checklist.
	if err := s.UpdateTask(ctx, task.ID, "Shareable link", "", nil); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetTask(ctx, task.Ref())
	if len(got.Checklist) != 0 {
		t.Fatalf("after clearing: %+v", got.Checklist)
	}
}

func TestExport(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	p := mustProject(t, s, "Nightlight", "NL")
	task := mustTask(t, s, p, "share link")
	_ = s.UpdateTask(ctx, task.ID, "share link", "body", []Step{{Text: "one"}})
	out, err := s.Export(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Projects) != 1 || len(out.Tasks) != 1 || len(out.Notes) != 1 {
		t.Fatalf("export %+v", out)
	}
	if out.Tasks[0].ID != "NL-1" || len(out.Tasks[0].Checklist) != 1 || out.Tasks[0].Checklist[0].Text != "one" {
		t.Fatalf("task %+v", out.Tasks[0])
	}
}

// The Done column of the board shows the most recently done tasks: not the newest
// tasks, and not the ones that the user archived alone.
func TestDoneTasks(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	p := mustProject(t, s, "Nightlight", "NL")
	var tasks []Task
	for _, title := range []string{"one", "two", "three", "four", "five"} {
		tasks = append(tasks, mustTask(t, s, p, title))
	}
	mustTask(t, s, p, "open")
	// Done in the order NL-4, NL-1, NL-3, NL-5, NL-2; then NL-5 is archived alone.
	for _, i := range []int{3, 0, 2, 4, 1} {
		if err := s.SetStatus(ctx, tasks[i].ID, StatusDone); err != nil {
			t.Fatal(err)
		}
	}
	// Set the done dates apart, so the order does not depend on the clock.
	for n, i := range []int{3, 0, 2, 4, 1} {
		if _, err := s.pool.Exec(ctx, `UPDATE tasks SET done_at = '2026-01-01'::timestamptz + make_interval(mins => $2) WHERE id = $1`,
			tasks[i].ID, n); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.ArchiveTask(ctx, tasks[4].ID); err != nil {
		t.Fatal(err)
	}

	refs := func(ts []Task) []string {
		var out []string
		for _, t := range ts {
			out = append(out, t.Ref())
		}
		return out
	}
	recent, err := s.DoneTasks(ctx, p.ID, 3)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := refs(recent), []string{"NL-2", "NL-3", "NL-1"}; !slices.Equal(got, want) {
		t.Errorf("3 most recent: %v, want %v", got, want)
	}
	all, err := s.DoneTasks(ctx, p.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := refs(all), []string{"NL-2", "NL-3", "NL-1", "NL-4"}; !slices.Equal(got, want) {
		t.Errorf("all: %v, want %v", got, want)
	}
}
