// Package api has the JSON types that the Docket server and the dk command exchange.
package api

import "time"

// Error is the body of each answer that is not a success.
type Error struct {
	Error string `json:"error"`           // a sentence for the user
	Field string `json:"field,omitempty"` // the part of the request that the server refused
}

// Project is a project with its task counts. Tasks archived alone do not count.
type Project struct {
	Key        string     `json:"key"`
	Name       string     `json:"name"`
	Color      string     `json:"color"`
	Open       int        `json:"open"`
	Done       int        `json:"done"`
	ArchivedAt *time.Time `json:"archived_at"`
}

// Task is a task as lists show it.
type Task struct {
	ID              string     `json:"id"` // for example NL-14
	Project         string     `json:"project"`
	Title           string     `json:"title"`
	Type            string     `json:"type"`
	Status          string     `json:"status"`
	Flagged         bool       `json:"flagged"`
	StepsDone       int        `json:"steps_done"`
	StepsTotal      int        `json:"steps_total"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	DoneAt          *time.Time `json:"done_at"`
	ArchivedAt      *time.Time `json:"archived_at"`
	ProjectArchived bool       `json:"project_archived"`
}

// MaxImageSize is the most bytes that one image can have.
const MaxImageSize = 500 << 10

// TaskDetail is a task with its description, checklist and images.
type TaskDetail struct {
	Task
	Body      string  `json:"body"`
	Checklist []Step  `json:"checklist"`
	Images    []Image `json:"images"`
}

// Image is an image of a task, without its data.
type Image struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Type      string    `json:"type"` // for example image/png
	Size      int       `json:"size"` // in bytes
	URL       string    `json:"url"`  // the path on the server that gives the data
	CreatedAt time.Time `json:"created_at"`
}

// Step is a checklist step.
type Step struct {
	ID   int64  `json:"id"`
	Text string `json:"text"`
	Done bool   `json:"done"`
}

// Hit is a task that a search found.
type Hit struct {
	Task
	Snippet string `json:"snippet,omitempty"` // the words of the description that match, when the title does not
}

// Notes is the Notes page of a project. A change sends Version back.
type Notes struct {
	Project   string    `json:"project"`
	Version   int64     `json:"version"`
	UpdatedAt time.Time `json:"updated_at"`
	Body      string    `json:"body"`
}

// The answers with more than one item.
type (
	Projects struct {
		Projects []Project `json:"projects"`
	}
	Tasks struct {
		Tasks []Task `json:"tasks"`
	}
	Now struct {
		Doing   []Task `json:"doing"`
		Flagged []Task `json:"flagged"`
	}
	Archive struct {
		Projects []Project `json:"projects"`
		Tasks    []Task    `json:"tasks"`
	}
	SearchResult struct {
		Tasks          []Hit `json:"tasks"`
		Total          int   `json:"total"`           // all the matches, also past the limit
		ArchivedHidden int   `json:"archived_hidden"` // archived matches that are not here
	}
)

// NewProject is the request that makes a project.
type NewProject struct {
	Name  string `json:"name"`
	Key   string `json:"key"`
	Color string `json:"color,omitempty"` // "" for the next free color
}

// ProjectChange changes some parts of a project. A nil part stays as it is.
type ProjectChange struct {
	Name     *string `json:"name,omitempty"`
	Key      *string `json:"key,omitempty"`
	Color    *string `json:"color,omitempty"`
	Archived *bool   `json:"archived,omitempty"`
}

// NewTask is the request that makes a task.
type NewTask struct {
	Project string   `json:"project"`
	Title   string   `json:"title"`
	Type    string   `json:"type,omitempty"`   // "" for feature
	Status  string   `json:"status,omitempty"` // "" for inbox
	Flagged bool     `json:"flagged,omitempty"`
	Body    string   `json:"body,omitempty"`
	Steps   []string `json:"steps,omitempty"`
}

// TaskChange changes some parts of a task. A nil or empty part stays as it is.
type TaskChange struct {
	Title      *string      `json:"title,omitempty"`
	Type       *string      `json:"type,omitempty"`
	Status     *string      `json:"status,omitempty"`
	Flagged    *bool        `json:"flagged,omitempty"`
	Body       *string      `json:"body,omitempty"`
	AppendBody string       `json:"append_body,omitempty"`
	AddSteps   []string     `json:"add_steps,omitempty"`
	Steps      []StepChange `json:"steps,omitempty"`
	Archived   *bool        `json:"archived,omitempty"`
}

// StepChange changes one checklist step.
type StepChange struct {
	ID     int64   `json:"id"`
	Text   *string `json:"text,omitempty"`
	Done   *bool   `json:"done,omitempty"`
	Remove bool    `json:"remove,omitempty"`
}

// Move is the request that moves a task to a different project.
type Move struct {
	Project string `json:"project"`
}

// SaveNotes is the request that replaces the notes. Version is the one that was read.
type SaveNotes struct {
	Body    string `json:"body"`
	Version int64  `json:"version"`
}

// MakeTasks is the request that makes tasks from lines of the notes, counted from 1.
type MakeTasks struct {
	Lines   []int `json:"lines"`
	Version int64 `json:"version"`
}
