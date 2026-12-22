package store

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func ptr[T any](v T) *T { return &v }

func wantInvalid(t *testing.T, err error, field string) {
	t.Helper()
	var v *ValidationError
	if !errors.As(err, &v) || v.Field != field {
		t.Errorf("got error %v, want a validation error for %s", err, field)
	}
}

func TestAddTask(t *testing.T) {
	s, ctx := testStore(t), context.Background()
	p := mustProject(t, s, "Nightlight", "NL")

	task, err := s.AddTask(ctx, p.ID, NewTask{Title: "Fix it", Type: TypeBugfix, Status: StatusDone, Flagged: true, Body: "Why\r\nhow", Steps: []string{"one", " two  words "}})
	if err != nil {
		t.Fatal(err)
	}
	if task.Ref() != "NL-1" || task.Type != TypeBugfix || task.Status != StatusDone || task.DoneAt == nil || !task.Flagged || task.Body != "Why\nhow" {
		t.Errorf("got %+v", task)
	}
	if len(task.Checklist) != 2 || task.Checklist[1].Text != "two words" {
		t.Errorf("checklist: %+v", task.Checklist)
	}

	// A refused part makes no task, and uses no number.
	for field, n := range map[string]NewTask{
		"type":   {Title: "x", Type: "nope"},
		"status": {Title: "x", Status: "nope"},
		"steps":  {Title: "x", Steps: []string{"ok", " "}},
		"body":   {Title: "x", Body: "a\x00b"},
		"title":  {Title: "a\x00b"},
	} {
		_, err := s.AddTask(ctx, p.ID, n)
		wantInvalid(t, err, field)
	}
	if task, err = s.AddTask(ctx, p.ID, NewTask{Title: "Next"}); err != nil || task.Ref() != "NL-2" || task.Status != StatusInbox || task.Type != TypeFeature {
		t.Errorf("got %+v, %v", task, err)
	}
}

func TestChangeTaskKeepsTheOtherParts(t *testing.T) {
	s, ctx := testStore(t), context.Background()
	p := mustProject(t, s, "Nightlight", "NL")
	task, err := s.AddTask(ctx, p.ID, NewTask{Title: "Title", Type: TypeBugfix, Status: StatusDone, Flagged: true, Body: "Body", Steps: []string{"one", "two"}})
	if err != nil {
		t.Fatal(err)
	}
	change := func(c TaskChange) Task {
		t.Helper()
		if err := s.ChangeTask(ctx, task.ID, c); err != nil {
			t.Fatal(err)
		}
		got, err := s.GetTask(ctx, "NL-1")
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	got := change(TaskChange{AppendBody: "\nMore\n"})
	if got.Body != "Body\n\nMore" || got.Title != "Title" || got.Type != TypeBugfix || !got.Flagged || got.Status != StatusDone || !got.DoneAt.Equal(*task.DoneAt) || len(got.Checklist) != 2 {
		t.Errorf("append changed another part: %+v", got)
	}
	if got = change(TaskChange{Status: ptr(StatusDone)}); !got.DoneAt.Equal(*task.DoneAt) {
		t.Error("done again changed the done date")
	}
	if got = change(TaskChange{Status: ptr(StatusTodo), Flagged: ptr(false), Body: ptr("")}); got.DoneAt != nil || got.Flagged || got.Body != "" {
		t.Errorf("got %+v", got)
	}

	one, two := got.Checklist[0].ID, got.Checklist[1].ID
	got = change(TaskChange{Steps: []StepChange{{ID: one, Remove: true}, {ID: two, Done: ptr(true)}}, AddSteps: []string{"three"}})
	if len(got.Checklist) != 2 || got.Checklist[0] != (ChecklistItem{two, "two", true}) || got.Checklist[1].Text != "three" {
		t.Errorf("checklist: %+v", got.Checklist)
	}
	// One refused part refuses all: the title stays. A step of another task is not a step of this one.
	other, _ := s.AddTask(ctx, p.ID, NewTask{Title: "Other", Steps: []string{"theirs"}})
	wantInvalid(t, s.ChangeTask(ctx, task.ID, TaskChange{Title: ptr("New"), Steps: []StepChange{{ID: other.Checklist[0].ID, Remove: true}}}), "steps")
	wantInvalid(t, s.ChangeTask(ctx, task.ID, TaskChange{AppendBody: strings.Repeat("x", maxBodyLen+1)}), "body")
	if got = change(TaskChange{Body: ptr(strings.Repeat("é", maxBodyLen))}); len([]rune(got.Body)) != maxBodyLen {
		t.Errorf("a description of the full length: %d characters", len([]rune(got.Body)))
	}
	if got = change(TaskChange{}); got.Title != "Title" {
		t.Errorf("title: %q", got.Title)
	}
	if err := s.ChangeTask(ctx, 999, TaskChange{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("got %v", err)
	}
}

func TestListTasks(t *testing.T) {
	s, ctx := testStore(t), context.Background()
	nl, hr := mustProject(t, s, "Nightlight", "NL"), mustProject(t, s, "Hearth", "HR")
	for _, n := range []NewTask{{Title: "1", Status: StatusDone}, {Title: "2"}, {Title: "3", Status: StatusTodo, Flagged: true}, {Title: "4", Status: StatusDoing, Type: TypeBugfix}, {Title: "5"}} {
		if _, err := s.AddTask(ctx, nl.ID, n); err != nil {
			t.Fatal(err)
		}
	}
	mustTask(t, s, hr, "other")
	gone, _ := s.GetTask(ctx, "NL-5")
	if err := s.ArchiveTask(ctx, gone.ID); err != nil {
		t.Fatal(err)
	}
	check := func(f TaskFilter, want string) {
		t.Helper()
		tasks, err := s.ListTasks(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		var refs []string
		for _, task := range tasks {
			refs = append(refs, task.Ref())
		}
		if got := strings.Join(refs, " "); got != want {
			t.Errorf("%+v: got %q, want %q", f, got, want)
		}
	}
	check(TaskFilter{}, "NL-4 NL-3 NL-2 NL-1 HR-1")
	check(TaskFilter{ProjectID: nl.ID, Statuses: []Status{StatusInbox, StatusDone}}, "NL-2 NL-1")
	check(TaskFilter{Type: TypeBugfix}, "NL-4")
	check(TaskFilter{Flagged: true}, "NL-3")
	if err := s.ArchiveProject(ctx, hr.ID); err != nil {
		t.Fatal(err)
	}
	check(TaskFilter{Statuses: []Status{StatusInbox}}, "NL-2")
	check(TaskFilter{ProjectID: hr.ID}, "HR-1") // by name, also when it is archived
	_, err := s.ListTasks(ctx, TaskFilter{Statuses: []Status{"nope"}})
	wantInvalid(t, err, "status")
}

func TestMakeTasks(t *testing.T) {
	s, ctx := testStore(t), context.Background()
	p := mustProject(t, s, "Nightlight", "NL")
	n, _ := s.Notes(ctx, p.ID)
	if _, err := s.SaveNotes(ctx, p.ID, "# Plan\n- one #bug\n- two\n- three", n.Version(), 0); err != nil {
		t.Fatal(err)
	}
	n, _ = s.Notes(ctx, p.ID)
	// The heading cannot become a task, so line 2 does not either.
	_, err := s.MakeTasks(ctx, p.ID, []int{2, 1}, n.Version())
	wantInvalid(t, err, "line")
	refs, err := s.MakeTasks(ctx, p.ID, []int{4, 2}, n.Version())
	if err != nil || strings.Join(refs, " ") != "NL-1 NL-2" {
		t.Fatalf("got %v, %v", refs, err)
	}
	if now, _ := s.Notes(ctx, p.ID); now.Body != "# Plan\n- one [NL-2]\n- two\n- three [NL-1]" {
		t.Errorf("notes: %q", now.Body)
	}
	if _, err := s.MakeTasks(ctx, p.ID, []int{3}, n.Version()); !errors.Is(err, ErrNotesChanged) {
		t.Errorf("an old version: got %v", err)
	}
}
