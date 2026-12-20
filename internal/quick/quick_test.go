package quick

import "testing"

func TestParse(t *testing.T) {
	keys := map[string]bool{"HR": true, "NL": true}
	isKey := func(k string) bool { return keys[k] }
	tests := []struct {
		line string
		want Task
	}{
		{"hr fix log tailing #bug !now", Task{Key: "HR", Title: "fix log tailing", Type: "bugfix", Flag: true}},
		{"HR fix log tailing", Task{Key: "HR", Title: "fix log tailing"}},
		{"  nl   #Enhancement  faster   start  ", Task{Key: "NL", Title: "faster start", Type: "enhancement"}},
		// Not a key: the word stays in the title.
		{"fix hr login", Task{Title: "fix hr login"}},
		{"bv pressed state", Task{Title: "bv pressed state"}},
		// Only the first word can be the key.
		{"fix NL", Task{Title: "fix NL"}},
		// The last type tag counts; words that only start like a tag stay.
		{"hr a #bug b #feature", Task{Key: "HR", Title: "a b", Type: "feature"}},
		{"hr #bugs and !nowhere #bugfix", Task{Key: "HR", Title: "#bugs and !nowhere", Type: "bugfix"}},
		{"hr !NOW", Task{Key: "HR", Flag: true}},
		{"hr", Task{Key: "HR"}},
		{"", Task{}},
	}
	for _, tt := range tests {
		if got := Parse(tt.line, isKey); got != tt.want {
			t.Errorf("Parse(%q) = %+v, want %+v", tt.line, got, tt.want)
		}
	}
}
