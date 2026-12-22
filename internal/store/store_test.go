package store

import (
	"context"
	"errors"
	"os"
	"slices"
	"sort"
	"strings"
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

// updateTask saves the edit form of a task as a page that loaded just now does.
func updateTask(s *Store, id int64, title, body string, steps []Step) error {
	ctx := context.Background()
	var ref string
	if err := s.pool.QueryRow(ctx, `SELECT p.key || '-' || t.seq FROM tasks t JOIN projects p ON p.id = t.project_id WHERE t.id = $1`, id).Scan(&ref); err != nil {
		return err
	}
	t, err := s.GetTask(ctx, ref)
	if err != nil {
		return err
	}
	return s.UpdateTask(ctx, id, t.EditVersion(), title, body, steps)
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
	inbox, now, archive, err := s.ViewCounts(ctx)
	if err != nil || inbox != 1 || now != 3 || archive != 0 {
		t.Fatalf("counts: inbox %d, now %d, archive %d, %v", inbox, now, archive, err)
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
	// The Archive number is the rows of the Archive screen: here only the project.
	if _, _, archive, _ := s.ViewCounts(ctx); archive != 1 {
		t.Fatalf("archive count with the project archived: %d, want 1", archive)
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
	if _, _, archive, _ := s.ViewCounts(ctx); archive != 1 {
		t.Fatalf("archive count with one task archived alone: %d, want 1", archive)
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
	err := updateTask(s, task.ID, "Shareable link", "Guests join.\r\n", []Step{{Text: "token"}, {Text: " "}, {Text: "join page"}, {Text: "expire"}})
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
	err = updateTask(s, task.ID, "Shareable link", "", []Step{{ID: expire.ID, Text: "expire"}, {ID: join.ID, Text: "join page for guests"}, {Text: "copy button"}})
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
	if err := updateTask(s, task.ID, "Shareable link", "", []Step{{ID: expire.ID, Text: ""}, {Text: "invite"}}); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetTask(ctx, task.Ref())
	if len(got.Checklist) != 1 || got.Checklist[0].Text != "invite" {
		t.Fatalf("after replacing all steps: %+v", got.Checklist)
	}

	// Clear the checklist.
	if err := updateTask(s, task.ID, "Shareable link", "", nil); err != nil {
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
	_ = updateTask(s, task.ID, "share link", "body", []Step{{Text: "one"}})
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

func TestNotes(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	p := mustProject(t, s, "Nightlight", "NL")

	n, err := s.Notes(ctx, p.ID)
	if err != nil || n.Body != "" || n.Version() == 0 {
		t.Fatalf("new notes: %+v, %v", n, err)
	}
	if _, err := s.SaveNotes(ctx, p.ID, "text", n.Version()+1, 0); !errors.Is(err, ErrNotesChanged) {
		t.Fatalf("save from an old version: %v", err)
	}
	if _, err := s.SaveNotes(ctx, p.ID, "Ideas\r\n\r\n- Lobby does not update #bug\r\n- Invite by email\r\n\r\n", n.Version(), 0); err != nil {
		t.Fatal(err)
	}
	saved, _ := s.Notes(ctx, p.ID)
	if saved.Body != "Ideas\n\n- Lobby does not update #bug\n- Invite by email" || saved.Version() == n.Version() {
		t.Fatalf("saved: %+v", saved)
	}

	ref, err := s.MakeTask(ctx, p.ID, 3, saved.Version())
	if err != nil || ref != "NL-1" {
		t.Fatalf("make task: %q, %v", ref, err)
	}
	task, _ := s.GetTask(ctx, ref)
	if task.Title != "Lobby does not update" || task.Type != TypeBugfix || task.Status != StatusInbox {
		t.Errorf("task %+v", task)
	}
	made, _ := s.Notes(ctx, p.ID)
	if made.Body != "Ideas\n\n- Lobby does not update [NL-1]\n- Invite by email" {
		t.Errorf("notes after make: %q", made.Body)
	}

	// Refused: a line with a task, a line that is not there, a version that is old.
	_, err = s.MakeTask(ctx, p.ID, 3, made.Version())
	wantField(t, err, "line")
	_, err = s.MakeTask(ctx, p.ID, 9, made.Version())
	wantField(t, err, "line")
	if _, err := s.MakeTask(ctx, p.ID, 4, saved.Version()); !errors.Is(err, ErrNotesChanged) {
		t.Errorf("make from an old version: %v", err)
	}

	// A save that also makes a task: when the task cannot be made, nothing is saved.
	_, err = s.SaveNotes(ctx, p.ID, "# Heading only", made.Version(), 1)
	wantField(t, err, "line")
	if again, _ := s.Notes(ctx, p.ID); again.Body != made.Body || again.Version() != made.Version() {
		t.Errorf("a refused save changed the notes: %+v", again)
	}
	ref, err = s.SaveNotes(ctx, p.ID, made.Body+"\n- Mobile app #enhancement", made.Version(), 5)
	if err != nil || ref != "NL-2" {
		t.Fatalf("save and make: %q, %v", ref, err)
	}
	if pr, _ := s.ProjectByKey(ctx, "NL"); pr.NextSeq != 3 {
		t.Errorf("next_seq = %d, want 3: a refused task used a number", pr.NextSeq)
	}

	refs, err := s.NoteRefs(ctx, []string{"NL-1", "NL-2", "NL-9", "XX-1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 2 || refs["NL-1"].Status != StatusInbox || refs["NL-2"].Archived {
		t.Errorf("refs %+v", refs)
	}

	// Two tabs make a task from the same page at once: one wins, the other is told.
	cur, _ := s.Notes(ctx, p.ID)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = s.MakeTask(ctx, p.ID, 4, cur.Version())
		}()
	}
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) || !(errors.Is(errs[0], ErrNotesChanged) || errors.Is(errs[1], ErrNotesChanged)) {
		t.Errorf("two makes at once: %v, %v", errs[0], errs[1])
	}

	// An archived project's notes do not change.
	if err := s.ArchiveProject(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	cur, _ = s.Notes(ctx, p.ID)
	_, err = s.SaveNotes(ctx, p.ID, "new", cur.Version(), 0)
	wantField(t, err, "project")
}

func TestSearch(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	nl := mustProject(t, s, "Nightlight", "NL")
	hr := mustProject(t, s, "hearth", "HR")
	link := mustTask(t, s, nl, "Shareable no-signup game link")
	if err := updateTask(s, link.ID, link.Title, "Guests join from a link, no account needed.", nil); err != nil {
		t.Fatal(err)
	}
	drop := mustTask(t, s, nl, "Drop guest games when they end")
	if err := s.SetStatus(ctx, drop.ID, StatusDone); err != nil {
		t.Fatal(err)
	}
	chat := mustTask(t, s, nl, "Guest chat in the lobby")
	if err := s.ArchiveTask(ctx, chat.ID); err != nil {
		t.Fatal(err)
	}
	access := mustTask(t, s, hr, "Guest access for family apps")
	mustTask(t, s, hr, "Log viewer: tail and filter")

	refs := func(r SearchResult) []string {
		var out []string
		for _, h := range r.Hits {
			out = append(out, h.Ref())
		}
		return out
	}

	// "gue" is the start of a word, so it finds "guest" while the user types.
	r, err := s.Search(ctx, SearchQuery{Text: "gue"})
	if err != nil {
		t.Fatal(err)
	}
	// Open tasks first, then done; the archived task does not show, but is counted.
	if got := refs(r); !slices.Equal(got, []string{access.Ref(), link.Ref(), drop.Ref()}) &&
		!slices.Equal(got, []string{link.Ref(), access.Ref(), drop.Ref()}) {
		t.Errorf("gue: got %v", got)
	}
	if r.Total != 3 || r.Archived != 1 {
		t.Errorf("gue: total %d, archived %d", r.Total, r.Archived)
	}
	for _, h := range r.Hits {
		switch h.Ref() {
		case link.Ref():
			// The match is only in the description, so the snippet shows it.
			if h.Title != link.Title || !strings.Contains(h.Snippet, MarkStart+"Guests"+MarkEnd) {
				t.Errorf("link: title %q, snippet %q", h.Title, h.Snippet)
			}
		case access.Ref():
			if h.Title != MarkStart+"Guest"+MarkEnd+" access for family apps" || h.Snippet != "" {
				t.Errorf("access: title %q, snippet %q", h.Title, h.Snippet)
			}
		}
	}

	// Archived tasks show when asked for, and so do the tasks of an archived project.
	if err := s.ArchiveProject(ctx, hr.ID); err != nil {
		t.Fatal(err)
	}
	r, _ = s.Search(ctx, SearchQuery{Text: "guest"})
	if r.Total != 2 || r.Archived != 2 {
		t.Errorf("guest, HR archived: total %d, archived %d", r.Total, r.Archived)
	}
	r, _ = s.Search(ctx, SearchQuery{Text: "guest", Archived: true})
	if r.Total != 4 || r.Archived != 0 || len(r.Hits) != 4 {
		t.Errorf("guest with archived: total %d, archived %d, hits %d", r.Total, r.Archived, len(r.Hits))
	}

	// The status filter, the project filter and the limit.
	r, _ = s.Search(ctx, SearchQuery{Text: "guest", Status: "done"})
	if got := refs(r); !slices.Equal(got, []string{drop.Ref()}) {
		t.Errorf("done: got %v", got)
	}
	r, _ = s.Search(ctx, SearchQuery{Text: "guest", Status: "open"})
	if got := refs(r); !slices.Equal(got, []string{link.Ref()}) {
		t.Errorf("open: got %v", got)
	}
	r, _ = s.Search(ctx, SearchQuery{Text: "guest", Archived: true, ProjectID: hr.ID})
	if got := refs(r); !slices.Equal(got, []string{access.Ref()}) {
		t.Errorf("hearth only: got %v", got)
	}
	r, _ = s.Search(ctx, SearchQuery{Text: "guest", Archived: true, Limit: 1})
	if r.Total != 4 || len(r.Hits) != 1 {
		t.Errorf("limit 1: total %d, hits %d", r.Total, len(r.Hits))
	}

	// A task ID finds its task, in capitals or not.
	r, _ = s.Search(ctx, SearchQuery{Text: "nl-2"})
	if got := refs(r); len(got) == 0 || got[0] != drop.Ref() {
		t.Errorf("nl-2: got %v", got)
	}
	// The ID of an archived task finds it also without Archived, and it is not counted
	// as hidden.
	r, _ = s.Search(ctx, SearchQuery{Text: "NL-3"})
	if got := refs(r); !slices.Equal(got, []string{chat.Ref()}) || r.Total != 1 || r.Archived != 0 {
		t.Errorf("nl-3, archived: got %v, total %d, archived %d", got, r.Total, r.Archived)
	}

	// Each word matches the start of a word as typed: also a word that the english
	// config drops ("in"), and a prefix longer than the stem ("taili" of "tailing").
	tail := mustTask(t, s, nl, "Fix log tailing")
	invite := mustTask(t, s, nl, "Invite friends")
	sortBy := mustTask(t, s, nl, "Sort by category")
	for _, c := range []struct{ text, ref, title string }{
		{"in", invite.Ref(), MarkStart + "Invite" + MarkEnd + " friends"},
		{"taili", tail.Ref(), "Fix log " + MarkStart + "tailing" + MarkEnd},
		{"log tailin", tail.Ref(), "Fix " + MarkStart + "log" + MarkEnd + " " + MarkStart + "tailing" + MarkEnd},
		// Another form of the word matches through its stem, and is marked.
		{"categories", sortBy.Ref(), "Sort by " + MarkStart + "category" + MarkEnd},
	} {
		r, err := s.Search(ctx, SearchQuery{Text: c.text})
		if err != nil {
			t.Fatal(err)
		}
		if got := refs(r); !slices.Equal(got, []string{c.ref}) || r.Hits[0].Title != c.title {
			t.Errorf("%q: got %v %+v", c.text, got, r.Hits)
		}
	}

	// Characters that are operators in a tsquery are only text.
	for _, text := range []string{`'`, `\`, `a'b`, `:*`, `& | ! ( )`, `<->`, `"guest`, `guest:*A`, `the`, `''''`, `\'`} {
		if _, err := s.Search(ctx, SearchQuery{Text: text}); err != nil {
			t.Errorf("%q: %v", text, err)
		}
	}
	r, _ = s.Search(ctx, SearchQuery{Text: "   "})
	if r.Total != 0 || r.Hits != nil {
		t.Errorf("empty: %+v", r)
	}
}

// A task that moves gets the next number of its new project and keeps the rest. Its old
// ID finds nothing, and no other task gets it.
func TestMoveTask(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	nl, hr := mustProject(t, s, "Nightlight", "NL"), mustProject(t, s, "hearth", "HR")
	mustTask(t, s, hr, "log tailing")
	task := mustTask(t, s, nl, "restart service")
	if err := updateTask(s, task.ID, "restart service", "by hand", []Step{{Text: "one"}}); err != nil {
		t.Fatal(err)
	}
	_ = s.SetStatus(ctx, task.ID, StatusDoing)
	_ = s.SetFlag(ctx, task.ID, true)

	if ref, err := s.MoveTask(ctx, task.ID, hr.ID); err != nil || ref != "HR-2" {
		t.Fatalf("got %q, %v, want HR-2", ref, err)
	}
	got, err := s.GetTask(ctx, "HR-2")
	if err != nil || got.ID != task.ID || got.ProjectName != "hearth" {
		t.Fatalf("got %+v, %v", got, err)
	}
	if got.Status != StatusDoing || !got.Flagged || got.Body != "by hand" || len(got.Checklist) != 1 {
		t.Fatalf("the move changed the task: %+v", got)
	}
	if _, err := s.GetTask(ctx, "NL-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("the old ID gives %v, want not found", err)
	}

	// The old number is not used again, and the key of the emptied project stays locked.
	if next := mustTask(t, s, nl, "new"); next.Ref() != "NL-2" {
		t.Fatalf("next task is %s, want NL-2", next.Ref())
	}
	_, err = s.UpdateProject(ctx, nl.ID, "Nightlight", "NT", nl.Color)
	wantField(t, err, "key")

	// A move into an archived project, or of no task, changes nothing.
	_ = s.ArchiveProject(ctx, nl.ID)
	_, err = s.MoveTask(ctx, task.ID, nl.ID)
	wantField(t, err, "project")
	if _, err := s.MoveTask(ctx, 999, hr.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("move of no task: %v", err)
	}
	if next := mustTask(t, s, hr, "after"); next.Ref() != "HR-3" {
		t.Fatalf("a refused move used a number: next is %s, want HR-3", next.Ref())
	}
}

// Moves into one project at the same time each get their own number.
func TestMoveTasksAtTheSameTime(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	nl, hr := mustProject(t, s, "Nightlight", "NL"), mustProject(t, s, "hearth", "HR")
	const n = 10
	refs, errs := make([]string, n), make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		task := mustTask(t, s, nl, "task")
		wg.Add(1)
		go func() {
			defer wg.Done()
			refs[i], errs[i] = s.MoveTask(ctx, task.ID, hr.ID)
		}()
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	slices.Sort(refs)
	if len(slices.Compact(refs)) != n {
		t.Fatalf("a number was given twice: %v", refs)
	}
}

func TestDescriptionLimit(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	task := mustTask(t, s, mustProject(t, s, "Nightlight", "NL"), "long")

	// Many different words with letters of 4 bytes: the search vector still has room.
	var b strings.Builder
	for i := 0; b.Len() < 4*maxBodyLen; i++ {
		b.WriteRune(rune(0x20000 + i%200))
		b.WriteRune(rune(0x20000 + i/200))
		b.WriteByte(' ')
	}
	full := string([]rune(b.String())[:maxBodyLen-1]) + "x"
	if err := updateTask(s, task.ID, "long", full, nil); err != nil {
		t.Fatalf("a description at the limit: %v", err)
	}
	wantField(t, updateTask(s, task.ID, "long", full+"x", nil), "body")
	if got, _ := s.GetTask(ctx, "NL-1"); got.Body != full {
		t.Fatal("the refused save changed the description")
	}
}
