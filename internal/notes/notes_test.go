package notes

import (
	"errors"
	"reflect"
	"testing"
)

func TestLines(t *testing.T) {
	src := "Board games at night.\nNo ads.\n\n### Must have\n- Guest play [NL-14]\n- Invite by email #bug\n  - nested idea\n\n```\n- not a line\n```\n\n> quoted idea\n\n| a | b |\n|---|---|\n| c | d |\n"
	b := []byte(src)
	type got struct {
		First, Last int
		Ref         string
		Tags        int
	}
	var lines []got
	for _, l := range Lines(Parse(b), b) {
		g := got{First: l.First, Last: l.Last, Tags: len(l.Tags)}
		if l.Ref != nil {
			g.Ref = l.Ref.Ref
		}
		lines = append(lines, g)
	}
	want := []got{
		{1, 2, "", 0},
		{5, 5, "NL-14", 0},
		{6, 6, "", 1},
		{7, 7, "", 0},
		{13, 13, "", 0},
	}
	if !reflect.DeepEqual(lines, want) {
		t.Fatalf("lines = %+v, want %+v", lines, want)
	}
	if refs := Refs(Parse([]byte("a [NL-1] b [NL-2]\n- c [NL-1]\n- `[NL-3]`\n- [NL-4](http://x)"))); !reflect.DeepEqual(refs, []string{"NL-1", "NL-2"}) {
		t.Errorf("refs = %v", refs)
	}
}

func TestPlan(t *testing.T) {
	tests := []struct {
		name  string
		src   string
		line  int
		title string
		typ   string
		out   string
	}{
		{"tag at the end", "- Lobby does not update #bug", 1, "Lobby does not update", "bugfix", "- Lobby does not update [NL-18]"},
		{"tag at the start keeps the list marker", "- #bug lobby breaks", 1, "lobby breaks", "bugfix", "- lobby breaks [NL-18]"},
		{"tag in the middle, any capitals", "Fix #Enhancement the thing", 1, "Fix the thing", "enhancement", "Fix the thing [NL-18]"},
		{"first tag sets the type, all go", "- #bug #feature fix it", 1, "fix it", "bugfix", "- fix it [NL-18]"},
		{"no tag", "1. Plain line", 1, "Plain line", "", "1. Plain line [NL-18]"},
		{"checkbox", "- [ ] check the box", 1, "check the box", "", "- [ ] check the box [NL-18]"},
		{"not tags", "a#bug and #bugs and #bug-ish", 1, "a#bug and #bugs and #bug-ish", "", "a#bug and #bugs and #bug-ish [NL-18]"},
		{"a link is not a task ID", "see [NL-1](http://x)", 1, "see [NL-1](http://x)", "", "see [NL-1](http://x) [NL-18]"},
		{"long paragraph, any of its lines", "first part #bug\nsecond part\n\nnext", 2, "first part second part", "bugfix", "first part\nsecond part [NL-18]\n\nnext"},
		{"nested item", "- top\n  - inner idea #enhancement\n- after", 2, "inner idea", "enhancement", "- top\n  - inner idea [NL-18]\n- after"},
		{"quote", "> quoted idea", 1, "quoted idea", "", "> quoted idea [NL-18]"},
		{"trailing spaces stay after the ID", "fix #bug  \n", 1, "fix", "bugfix", "fix [NL-18] \n"},
		{"other lines do not change", "# Head\n\n- one\n- two #bug\n- three", 4, "two", "bugfix", "# Head\n\n- one\n- two [NL-18]\n- three"},
		{"text after a task ID mid-line", "after [NL-2] comes this", 1, "after [NL-2] comes this", "", "after [NL-2] comes this [NL-18]"},
		{"two tags at the end", "fix #bug #feature", 1, "fix", "bugfix", "fix [NL-18]"},
		{"two tags at the end, then a stop", "fix #bug #feature.", 1, "fix .", "bugfix", "fix . [NL-18]"},
		{"two tags at the end of an item", "- crash on login #bug #enhancement", 1, "crash on login", "bugfix", "- crash on login [NL-18]"},
		{"three tags at the end", "fix #bug #feature #enhancement", 1, "fix", "bugfix", "fix [NL-18]"},
		{"a tag then # stays text", "- #bug # of players wrong", 1, "# of players wrong", "bugfix", "- \\# of players wrong [NL-18]"},
		{"a tag then a number stays text", "#bug 1. step fails", 1, "1. step fails", "bugfix", "1\\. step fails [NL-18]"},
		{"a tag then a quote marker stays text", "> #bug > nested", 1, "> nested", "bugfix", "> \\> nested [NL-18]"},
		{"a tag then a list marker stays text", "- #feature - dash", 1, "- dash", "feature", "- \\- dash [NL-18]"},
		{"a tag then emphasis keeps it", "- #bug *soon* fix", 1, "*soon* fix", "bugfix", "- *soon* fix [NL-18]"},
		{"a tag then a task ID keeps it", "#bug [NL-2] again", 1, "[NL-2] again", "bugfix", "[NL-2] again [NL-18]"},
		{"a tag then many spaces", "- #bug      wide", 1, "wide", "bugfix", "- wide [NL-18]"},
		{"a tag at the start of a second line", "first\n#bug - second", 2, "first - second", "bugfix", "first\n\\- second [NL-18]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			task, err := Plan(tt.src, tt.line)
			if err != nil {
				t.Fatal(err)
			}
			if task.Title != tt.title || task.Type != tt.typ {
				t.Errorf("title, type = %q, %q; want %q, %q", task.Title, task.Type, tt.title, tt.typ)
			}
			if out := task.Apply("NL-18"); out != tt.out {
				t.Errorf("Apply = %q, want %q", out, tt.out)
			}
		})
	}
}

func TestPlanRefused(t *testing.T) {
	src := "# Head\n\n- has one [NL-3]\n- #bug\n\n```\ncode\n```\n\n| a |\n|---|\n| b |\n"
	var has *HasTaskError
	if _, err := Plan(src, 3); !errors.As(err, &has) || has.Ref != "NL-3" {
		t.Errorf("line with a task: err = %v", err)
	}
	if _, err := Plan(src, 4); !errors.Is(err, ErrNoText) {
		t.Errorf("only a tag: err = %v", err)
	}
	for _, n := range []int{0, 1, 2, 7, 12, 99} {
		if _, err := Plan(src, n); !errors.Is(err, ErrNoLine) {
			t.Errorf("line %d: err = %v, want ErrNoLine", n, err)
		}
	}
}
