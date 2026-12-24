package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/khushmeeet/docket/internal/api"
)

// replaceText turns on what writes over text that is already there: "dk edit" with --title,
// --body or --body-file, and "dk notes save". It is off for now, because Docket keeps no
// old versions. To turn it on, set it to true and install dk again. The tests cover both.
var replaceText = false

// command is one command. setup adds its flags to fs and gives the function that runs it.
type command struct {
	name  string // one word, or two such as "step add"
	alias string
	args  string
	short string
	long  string
	setup func(fs *flag.FlagSet) func(a *app, args []string) error

	replaces bool // it needs replaceText
	local    bool // it uses no server
}

func (c *command) off() bool { return c.replaces && !replaceText }

func (c *command) offError() error {
	return usagef("\"dk %s\" is off for now, because it replaces text and Docket keeps no old versions. "+
		"\"dk notes append\" adds text.", c.name)
}

func (c *command) usage() string { return strings.TrimSpace(c.name + " " + c.args) }

var commands []command

func init() { // not a plain value, because the help commands read the list
	commands = []command{
		{name: "now", short: "List the tasks in Doing and the flagged tasks, from all projects", setup: noFlags(now)},
		{name: "inbox", short: "List the tasks in Inbox, from all projects", setup: noFlags(inbox)},
		{name: "list", short: "List tasks, the open ones unless --status says otherwise", setup: list},
		{name: "show", args: "ID...", short: "Show a task with its description and checklist, and the names of its images", setup: noFlags(show)},
		{name: "search", args: "WORDS", short: "Find tasks by the words in their titles and descriptions", setup: search,
			long: "Each word matches the start of a word. All the words must match."},
		{name: "add", args: "TITLE", short: "Make a task, in Inbox unless --status says otherwise", setup: add},
		{name: "edit", args: "ID", short: "Change parts of a task; the other parts stay", setup: edit},
		{name: "status", args: "ID... STATUS", short: "Set the status: inbox, todo, doing or done", setup: noFlags(status)},
		{name: "flag", args: "ID...", short: "Set the flag, which puts a task on Now", setup: noFlags(setFlag(true))},
		{name: "unflag", args: "ID...", short: "Remove the flag", setup: noFlags(setFlag(false))},
		{name: "move", args: "ID KEY", short: "Move a task to a different project, which gives it a new ID", setup: noFlags(move),
			long: "The old ID stops working. Links and notes that name it do not change."},
		{name: "archive", args: "ID...", short: "Archive tasks", setup: noFlags(setArchived(true))},
		{name: "restore", args: "ID...", short: "Restore archived tasks", setup: noFlags(setArchived(false))},
		{name: "archived", short: "List the archived projects and tasks", setup: noFlags(archived)},
		{name: "step add", args: "ID TEXT...", short: "Add checklist steps; each argument is one step", setup: noFlags(stepAdd)},
		{name: "step check", args: "ID N...", short: "Mark steps as done, by their numbers in dk show", setup: noFlags(stepChange(checkStep(true)))},
		{name: "step uncheck", args: "ID N...", short: "Mark steps as not done", setup: noFlags(stepChange(checkStep(false)))},
		{name: "step edit", args: "ID N TEXT", short: "Change the text of a step", setup: noFlags(stepEdit)},
		{name: "step remove", args: "ID N...", short: "Remove steps", setup: noFlags(stepChange(removeStep))},
		{name: "image get", args: "ID [N...]", short: "Save the images of a task as files, and print their paths", setup: imageGet,
			long: "The numbers are the ones in dk show. Without numbers, it saves all the images."},
		{name: "image add", args: "ID FILE...", short: "Add image files to a task: PNG, JPEG, GIF or WebP", setup: noFlags(imageAdd),
			long: "An image has 500 KB at most. dk shrinks a larger one, but not a GIF or other moving image.\nOnly the web pages can remove an image."},
		{name: "projects", short: "List the projects", setup: noFlags(projects)},
		{name: "project", alias: "project show", args: "KEY", short: "Show a project and its open tasks", setup: noFlags(project)},
		{name: "project add", args: "NAME --key KEY", short: "Make a project", setup: projectAdd,
			long: "A key has 2 to 4 letters or digits, and starts with a letter."},
		{name: "project edit", args: "KEY", short: "Change the name, the color or the key of a project", setup: projectEdit,
			long: "The key can change only before the project has its first task."},
		{name: "project archive", args: "KEY", short: "Archive a project with its tasks", setup: noFlags(projectArchive(true))},
		{name: "project restore", args: "KEY", short: "Restore an archived project", setup: noFlags(projectArchive(false))},
		{name: "notes", alias: "notes show", args: "[KEY]", short: "Print the notes of a project, in Markdown", setup: notes,
			long: "The version goes to stderr: \"notes task\" needs it."},
		{name: "notes append", args: "[TEXT]", short: "Add text at the end of the notes, from the argument or stdin", setup: notesAppend},
		{name: "notes save", args: "--version N", short: "Replace all the notes with the text on stdin or in --file", setup: notesSave, replaces: true,
			long: "Docket refuses the text if the notes changed after the version that you read."},
		{name: "notes task", args: "LINE... --version N", short: "Make tasks from lines of the notes; \"dk notes -n\" gives the numbers", setup: notesTask,
			long: "The line becomes the title, and a tag such as #bug sets the type. The task ID goes at the end of the line."},
		{name: "export", short: "Print all of Docket's data as JSON, with the names of the images but not the files", setup: noFlags(export)},
		{name: "config", short: "Show the server that dk uses, and where that is set", setup: noFlags(showConfig), local: true},
		{name: "config server", args: "ADDRESS", short: "Save the address of the server, for all later commands", setup: noFlags(configServer), local: true,
			long: "--server and DOCKET_URL go before the saved address."},
	}
}

func noFlags(run func(a *app, args []string) error) func(*flag.FlagSet) func(*app, []string) error {
	return func(*flag.FlagSet) func(*app, []string) error { return run }
}

// optional is a text flag that knows if the user gave it.
type optional struct{ p *string }

func (o *optional) String() string {
	if o.p == nil {
		return ""
	}
	return *o.p
}

func (o *optional) Set(s string) error { o.p = &s; return nil }

// many is a text flag that the user can give more than once.
type many []string

func (m *many) String() string     { return strings.Join(*m, ", ") }
func (m *many) Set(s string) error { *m = append(*m, s); return nil }

func noArgs(args []string) error {
	if len(args) > 0 {
		return usagef("unexpected argument %q.", args[0])
	}
	return nil
}

// needs checks the number of arguments. most 0 is no limit.
func needs(args []string, least, most int) error {
	if len(args) < least {
		return usagef("an argument is missing.")
	}
	if most > 0 && len(args) > most {
		return usagef("unexpected argument %q. Put text with spaces in quotes.", args[most])
	}
	return nil
}

func projectFlag(fs *flag.FlagSet) *string {
	return fs.String("p", "", "`KEY` of the project (default: DOCKET_PROJECT)")
}

func (a *app) project(p string) string {
	if p == "" {
		return a.Getenv("DOCKET_PROJECT")
	}
	return p
}

func (a *app) needProject(p string) (string, error) {
	if p = a.project(p); p == "" {
		return "", usagef("name the project with -p KEY, or set DOCKET_PROJECT.")
	}
	return p, nil
}

// typeName allows bug for bugfix, as the tags in the notes do. The server checks the rest.
func typeName(s string) string {
	if s = strings.ToLower(s); s == "bug" {
		return "bugfix"
	}
	return s
}

// text gives the text of a flag, or of the file that its -file flag names; - is stdin.
// It gives nil when the user gave neither.
func (a *app) text(name string, value, file optional) (*string, error) {
	if value.p != nil && file.p != nil {
		return nil, usagef("use --%s or --%s-file, not both.", name, name)
	}
	if file.p == nil {
		return value.p, nil
	}
	s, err := a.readFile(*file.p)
	return &s, err
}

func (a *app) readFile(name string) (string, error) {
	var b []byte
	var err error
	if name == "-" {
		b, err = io.ReadAll(a.Stdin)
	} else {
		b, err = os.ReadFile(name)
	}
	return string(b), err
}

func now(a *app, args []string) error {
	if err := noArgs(args); err != nil {
		return err
	}
	var out api.Now
	if err := a.get("/api/now", &out); err != nil {
		return err
	}
	return a.print(out, func() {
		a.printGroup("Doing", out.Doing)
		fmt.Fprintln(a.Stdout)
		a.printGroup("Flagged", out.Flagged)
	})
}

func inbox(a *app, args []string) error {
	if err := noArgs(args); err != nil {
		return err
	}
	return a.listTasks("/api/inbox", 0)
}

// listTasks gets tasks and prints them, limit at most. A cut list says so on stderr.
func (a *app) listTasks(path string, limit int) error {
	var out api.Tasks
	if err := a.get(path, &out); err != nil {
		return err
	}
	if n := len(out.Tasks); limit > 0 && n > limit {
		out.Tasks = out.Tasks[:limit]
		fmt.Fprintf(a.Stderr, "dk: these are the first %d of %d tasks. --limit 0 gives all.\n", limit, n)
	}
	return a.print(out, func() {
		if len(out.Tasks) == 0 {
			fmt.Fprintln(a.Stdout, "No tasks.")
		}
		a.printTasks(out.Tasks)
	})
}

func list(fs *flag.FlagSet) func(*app, []string) error {
	p := projectFlag(fs)
	all := fs.Bool("A", false, "all projects, also when DOCKET_PROJECT is set")
	status := fs.String("status", "", "only these `STATUSES`, separated by commas, or all")
	typ := fs.String("type", "", "only this `TYPE`")
	flagged := fs.Bool("flagged", false, "only flagged tasks")
	limit := fs.Int("limit", 100, "the most tasks to print, as a `NUMBER`; 0 for all (default 100)")
	return func(a *app, args []string) error {
		if err := noArgs(args); err != nil {
			return err
		}
		q := url.Values{}
		if key := a.project(*p); key != "" && !*all {
			q.Set("project", key)
		}
		if *status != "" {
			q.Set("status", strings.ToLower(*status))
		}
		if *typ != "" {
			q.Set("type", typeName(*typ))
		}
		if *flagged {
			q.Set("flagged", "1")
		}
		return a.listTasks("/api/tasks?"+q.Encode(), *limit)
	}
}

func show(a *app, args []string) error {
	if err := needs(args, 1, 0); err != nil {
		return err
	}
	var tasks []api.TaskDetail
	for _, id := range args {
		var t api.TaskDetail
		if err := a.get(path("tasks", id), &t); err != nil {
			return err
		}
		tasks = append(tasks, t)
	}
	return a.printDetails(tasks, func(t api.TaskDetail) { a.printTask(t) })
}

// printDetails prints one task as a JSON object, and more than one as a JSON array.
func (a *app) printDetails(tasks []api.TaskDetail, text func(api.TaskDetail)) error {
	var v any = tasks
	if len(tasks) == 1 {
		v = tasks[0]
	}
	return a.print(v, func() {
		for i, t := range tasks {
			if i > 0 {
				fmt.Fprint(a.Stdout, "\n---\n\n")
			}
			text(t)
		}
	})
}

func search(fs *flag.FlagSet) func(*app, []string) error {
	p := projectFlag(fs)
	all := fs.Bool("A", false, "all projects, also when DOCKET_PROJECT is set")
	status := fs.String("status", "", "only open or done tasks, as `open|done`")
	arch := fs.Bool("archived", false, "also archived tasks, and the tasks of archived projects")
	limit := fs.Int("limit", 20, "the most tasks to print, as a `NUMBER` up to 200 (default 20)")
	return func(a *app, args []string) error {
		if err := needs(args, 1, 0); err != nil {
			return err
		}
		if *limit < 1 || *limit > 200 {
			return usagef("--limit is a number from 1 to 200.")
		}
		q := url.Values{"q": {strings.Join(args, " ")}, "limit": {strconv.Itoa(*limit)}}
		if key := a.project(*p); key != "" && !*all {
			q.Set("project", key)
		}
		if *status != "" {
			q.Set("status", strings.ToLower(*status))
		}
		if *arch {
			q.Set("archived", "1")
		}
		var out api.SearchResult
		if err := a.get("/api/search?"+q.Encode(), &out); err != nil {
			return err
		}
		return a.print(out, func() {
			if len(out.Tasks) == 0 {
				fmt.Fprintln(a.Stdout, "No tasks.")
			}
			for _, h := range out.Tasks {
				fmt.Fprintf(a.Stdout, "%s  %s  %s  %s\n", h.ID, h.Status, h.Type, h.Title+marks(h.Task))
				if h.Snippet != "" {
					fmt.Fprintf(a.Stdout, "    %s\n", h.Snippet)
				}
			}
			if out.Total > len(out.Tasks) {
				fmt.Fprintf(a.Stdout, "These are the first %d of %d matches.\n", len(out.Tasks), out.Total)
			}
			if out.ArchivedHidden > 0 {
				fmt.Fprintf(a.Stdout, "%d archived tasks also match. --archived shows them.\n", out.ArchivedHidden)
			}
		})
	}
}

func add(fs *flag.FlagSet) func(*app, []string) error {
	p := projectFlag(fs)
	var in api.NewTask
	var body, file optional
	fs.StringVar(&in.Type, "type", "", "`TYPE`: feature, enhancement or bugfix (default feature)")
	fs.StringVar(&in.Status, "status", "", "`STATUS`: inbox, todo, doing or done (default inbox)")
	fs.BoolVar(&in.Flagged, "flag", false, "set the flag")
	fs.Var(&body, "body", "the description, as Markdown `TEXT`")
	fs.Var(&file, "body-file", "read the description from `FILE`; - is stdin")
	fs.Var((*many)(&in.Steps), "step", "a checklist step, as `TEXT`; use it again for each step")
	return func(a *app, args []string) error {
		if err := needs(args, 1, 1); err != nil {
			return err
		}
		var err error
		if in.Project, err = a.needProject(*p); err != nil {
			return err
		}
		text, err := a.text("body", body, file)
		if err != nil {
			return err
		}
		if text != nil {
			in.Body = *text
		}
		in.Title, in.Type, in.Status = args[0], typeName(in.Type), strings.ToLower(in.Status)
		var t api.TaskDetail
		if err := a.api.do(a.ctx, http.MethodPost, "/api/tasks", in, &t); err != nil {
			return err
		}
		return a.print(t, func() { a.printTasks([]api.Task{t.Task}) })
	}
}

func edit(fs *flag.FlagSet) func(*app, []string) error {
	var title, typ, status, body, bodyFile, more, appFile optional
	var steps many
	replace := func(o *optional, name, usage string) {
		if !replaceText {
			usage = "" // the help does not show it
		}
		fs.Var(o, name, usage)
	}
	replace(&title, "title", "the new title, as `TEXT`")
	fs.Var(&typ, "type", "`TYPE`: feature, enhancement or bugfix")
	fs.Var(&status, "status", "`STATUS`: inbox, todo, doing or done")
	replace(&body, "body", "replace the description with this Markdown `TEXT`")
	replace(&bodyFile, "body-file", "replace the description with the text of `FILE`; - is stdin")
	fs.Var(&more, "append", "add this Markdown `TEXT` below the description")
	fs.Var(&appFile, "append-file", "add the text of `FILE` below the description; - is stdin")
	fs.Var(&steps, "step", "add a checklist step, as `TEXT`; use it again for each step")
	return func(a *app, args []string) error {
		if err := needs(args, 1, 1); err != nil {
			return err
		}
		if !replaceText && (title.p != nil || body.p != nil || bodyFile.p != nil) {
			return usagef("--title, --body and --body-file are off for now, because they replace text and " +
				"Docket keeps no old versions. --append adds text below the description. Nothing is changed.")
		}
		c := api.TaskChange{Title: title.p, AddSteps: steps}
		if typ.p != nil {
			s := typeName(*typ.p)
			c.Type = &s
		}
		if status.p != nil {
			s := strings.ToLower(*status.p)
			c.Status = &s
		}
		var err error
		if c.Body, err = a.text("body", body, bodyFile); err != nil {
			return err
		}
		extra, err := a.text("append", more, appFile)
		if err != nil {
			return err
		}
		if extra != nil {
			if strings.TrimSpace(*extra) == "" {
				return usagef("the text to append is empty.")
			}
			c.AppendBody = *extra
		}
		if c.Title == nil && c.Type == nil && c.Status == nil && c.Body == nil && extra == nil && len(steps) == 0 {
			return usagef("say what to change, for example --status or --append.")
		}
		return a.changeTasks(args, c)
	}
}

// changeTasks makes one change to each task, and prints each task after its change.
// It stops at the first task that Docket refuses; the ones before it are changed.
func (a *app) changeTasks(ids []string, c api.TaskChange) error {
	var done []api.TaskDetail
	var failed error
	for _, id := range ids {
		var t api.TaskDetail
		if failed = a.api.do(a.ctx, http.MethodPatch, path("tasks", id), c, &t); failed != nil {
			break
		}
		done = append(done, t)
	}
	if len(done) > 0 {
		var v any = done
		if len(ids) == 1 {
			v = done[0]
		}
		if err := a.print(v, func() {
			rows := make([]api.Task, len(done))
			for i, t := range done {
				rows[i] = t.Task
			}
			a.printTasks(rows)
		}); err != nil {
			return err
		}
	}
	return failed
}

func status(a *app, args []string) error {
	if err := needs(args, 2, 0); err != nil {
		return err
	}
	last := len(args) - 1
	s := strings.ToLower(args[last])
	return a.changeTasks(args[:last], api.TaskChange{Status: &s})
}

func setFlag(on bool) func(*app, []string) error {
	return func(a *app, args []string) error {
		if err := needs(args, 1, 0); err != nil {
			return err
		}
		return a.changeTasks(args, api.TaskChange{Flagged: &on})
	}
}

func setArchived(on bool) func(*app, []string) error {
	return func(a *app, args []string) error {
		if err := needs(args, 1, 0); err != nil {
			return err
		}
		for _, id := range args {
			if !strings.Contains(id, "-") {
				return usagef("%q is not a task ID. For a project, use \"dk project archive\" or \"dk project restore\".", id)
			}
		}
		return a.changeTasks(args, api.TaskChange{Archived: &on})
	}
}

func move(a *app, args []string) error {
	if err := needs(args, 2, 2); err != nil {
		return err
	}
	var t api.TaskDetail
	if err := a.api.do(a.ctx, http.MethodPost, path("tasks", args[0], "move"), api.Move{Project: args[1]}, &t); err != nil {
		return err
	}
	return a.print(t, func() {
		if old := strings.ToUpper(args[0]); old != t.ID {
			fmt.Fprintf(a.Stdout, "%s is now %s.\n", old, t.ID)
		}
		a.printTasks([]api.Task{t.Task})
	})
}

func archived(a *app, args []string) error {
	if err := noArgs(args); err != nil {
		return err
	}
	var out api.Archive
	if err := a.get("/api/archive", &out); err != nil {
		return err
	}
	return a.print(out, func() {
		fmt.Fprintf(a.Stdout, "Projects (%d)\n", len(out.Projects))
		a.printProjects(out.Projects)
		fmt.Fprintln(a.Stdout)
		a.printGroup("Tasks", out.Tasks)
	})
}

func (a *app) changeSteps(id string, c api.TaskChange) error {
	var t api.TaskDetail
	if err := a.api.do(a.ctx, http.MethodPatch, path("tasks", id), c, &t); err != nil {
		return err
	}
	return a.print(t, func() { a.printSteps(t) })
}

func stepAdd(a *app, args []string) error {
	if err := needs(args, 2, 0); err != nil {
		return err
	}
	return a.changeSteps(args[0], api.TaskChange{AddSteps: args[1:]})
}

func checkStep(done bool) func(int64) api.StepChange {
	return func(id int64) api.StepChange { return api.StepChange{ID: id, Done: &done} }
}

func removeStep(id int64) api.StepChange { return api.StepChange{ID: id, Remove: true} }

// stepChange changes the steps with the numbers in args. The numbers are the places in
// the checklist; the request sends the IDs of the steps.
func stepChange(change func(id int64) api.StepChange) func(*app, []string) error {
	return func(a *app, args []string) error {
		if err := needs(args, 2, 0); err != nil {
			return err
		}
		var c api.TaskChange
		ids, err := a.stepIDs(args[0], args[1:])
		if err != nil {
			return err
		}
		for _, id := range ids {
			c.Steps = append(c.Steps, change(id))
		}
		return a.changeSteps(args[0], c)
	}
}

func stepEdit(a *app, args []string) error {
	if err := needs(args, 3, 3); err != nil {
		return err
	}
	ids, err := a.stepIDs(args[0], args[1:2])
	if err != nil {
		return err
	}
	return a.changeSteps(args[0], api.TaskChange{Steps: []api.StepChange{{ID: ids[0], Text: &args[2]}}})
}

func (a *app) stepIDs(task string, numbers []string) ([]int64, error) {
	ns, err := numbersOf(numbers)
	if err != nil {
		return nil, err
	}
	var t api.TaskDetail
	if err := a.get(path("tasks", task), &t); err != nil {
		return nil, err
	}
	var ids []int64
	for _, n := range ns {
		if n > len(t.Checklist) {
			return nil, &apiError{http.StatusNotFound, fmt.Sprintf("%s has no step %d. It has %d steps.", t.ID, n, len(t.Checklist))}
		}
		ids = append(ids, t.Checklist[n-1].ID)
	}
	return ids, nil
}

// numbersOf reads numbers from 1, and drops the ones that come again.
func numbersOf(args []string) ([]int, error) {
	var out []int
	seen := map[int]bool{}
	for _, s := range args {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			return nil, usagef("%q is not a number from 1.", s)
		}
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	return out, nil
}

func projects(a *app, args []string) error {
	if err := noArgs(args); err != nil {
		return err
	}
	var out api.Projects
	if err := a.get("/api/projects", &out); err != nil {
		return err
	}
	return a.print(out, func() {
		if len(out.Projects) == 0 {
			fmt.Fprintln(a.Stdout, "No projects. Make one with: dk project add NAME --key KEY")
		}
		a.printProjects(out.Projects)
	})
}

func project(a *app, args []string) error {
	if err := needs(args, 1, 1); err != nil {
		return err
	}
	var out struct {
		api.Project
		api.Tasks
	}
	if err := a.get(path("projects", args[0]), &out.Project); err != nil {
		return err
	}
	if err := a.get("/api/tasks?project="+url.QueryEscape(out.Key), &out.Tasks); err != nil {
		return err
	}
	return a.print(out, func() {
		a.printProjects([]api.Project{out.Project})
		if len(out.Tasks.Tasks) > 0 {
			fmt.Fprintln(a.Stdout)
			a.printTasks(out.Tasks.Tasks)
		}
	})
}

// The project colors, by the names that the web pages show.
var colors = map[string]string{
	"amber": "#E9B83A", "coral": "#F0896A", "pink": "#E57AA8", "violet": "#A98BE0",
	"blue": "#5F9FF0", "teal": "#4FB8B0", "green": "#6CC08B", "stone": "#A89F90",
}

const colorUsage = "`COLOR`: amber, coral, pink, violet, blue, teal, green or stone"

// color gives the value of a color name. The server refuses one that it does not know.
func color(name string) string {
	if hex, ok := colors[strings.ToLower(name)]; ok {
		return hex
	}
	return name
}

func projectAdd(fs *flag.FlagSet) func(*app, []string) error {
	key := fs.String("key", "", "`KEY` for the task IDs, for example NL")
	col := fs.String("color", "", colorUsage+" (default: the next free one)")
	return func(a *app, args []string) error {
		if err := needs(args, 1, 1); err != nil {
			return err
		}
		if *key == "" {
			return usagef("give the project a key with --key.")
		}
		return a.changeProject(http.MethodPost, "/api/projects", api.NewProject{Name: args[0], Key: *key, Color: color(*col)})
	}
}

func projectEdit(fs *flag.FlagSet) func(*app, []string) error {
	var name, key, col optional
	fs.Var(&name, "name", "the new name, as `TEXT`")
	fs.Var(&key, "key", "the new `KEY`")
	fs.Var(&col, "color", colorUsage)
	return func(a *app, args []string) error {
		if err := needs(args, 1, 1); err != nil {
			return err
		}
		if name.p == nil && key.p == nil && col.p == nil {
			return usagef("say what to change: --name, --key or --color.")
		}
		c := api.ProjectChange{Name: name.p, Key: key.p}
		if col.p != nil {
			hex := color(*col.p)
			c.Color = &hex
		}
		return a.changeProject(http.MethodPatch, path("projects", args[0]), c)
	}
}

func projectArchive(on bool) func(*app, []string) error {
	return func(a *app, args []string) error {
		if err := needs(args, 1, 1); err != nil {
			return err
		}
		return a.changeProject(http.MethodPatch, path("projects", args[0]), api.ProjectChange{Archived: &on})
	}
}

func (a *app) changeProject(method, path string, in any) error {
	var p api.Project
	if err := a.api.do(a.ctx, method, path, in, &p); err != nil {
		return err
	}
	return a.print(p, func() { a.printProjects([]api.Project{p}) })
}

func notes(fs *flag.FlagSet) func(*app, []string) error {
	p := projectFlag(fs)
	numbers := fs.Bool("n", false, "put its number before each line")
	return func(a *app, args []string) error {
		if err := needs(args, 0, 1); err != nil {
			return err
		}
		if len(args) == 1 {
			if *p != "" {
				return usagef("name the project once.")
			}
			*p = args[0]
		}
		key, err := a.needProject(*p)
		if err != nil {
			return err
		}
		var n api.Notes
		if err := a.get(path("projects", key, "notes"), &n); err != nil {
			return err
		}
		return a.print(n, func() {
			if *numbers && n.Body != "" {
				for i, line := range strings.Split(n.Body, "\n") {
					fmt.Fprintf(a.Stdout, "%4d  %s\n", i+1, line)
				}
			} else if n.Body != "" {
				fmt.Fprintln(a.Stdout, n.Body)
			}
			fmt.Fprintf(a.Stderr, "version: %d\n", n.Version)
		})
	}
}

// saved is the answer to a change of the notes, which has no data.
func (a *app) saved(key string) error {
	return a.print(struct {
		Project string `json:"project"`
		Saved   bool   `json:"saved"`
	}{strings.ToUpper(key), true}, func() { fmt.Fprintf(a.Stdout, "Saved the notes of %s.\n", strings.ToUpper(key)) })
}

func notesSave(fs *flag.FlagSet) func(*app, []string) error {
	p := projectFlag(fs)
	version := fs.Int64("version", -1, "the version that you read, as a `NUMBER`")
	file := fs.String("file", "-", "read the text from `FILE`; - is stdin (default -)")
	return func(a *app, args []string) error {
		if err := noArgs(args); err != nil {
			return err
		}
		key, err := a.needProject(*p)
		if err != nil {
			return err
		}
		if *version < 0 {
			return usagef("give --version. \"dk notes\" prints it with the text.")
		}
		body, err := a.readFile(*file)
		if err != nil {
			return err
		}
		if err := a.api.do(a.ctx, http.MethodPut, path("projects", key, "notes"), api.SaveNotes{Body: body, Version: *version}, &struct{}{}); err != nil {
			return err
		}
		return a.saved(key)
	}
}

var listItem = regexp.MustCompile(`^\s*([-*+]|\d+[.)])\s`)

// joinNotes puts more below body. An empty line goes between them, unless both sides
// are list items, which then stay one list.
func joinNotes(body, more string) string {
	body, more = strings.TrimRight(body, " \t\r\n"), strings.Trim(more, "\r\n")
	if body == "" {
		return more
	}
	last := body[strings.LastIndexByte(body, '\n')+1:]
	if listItem.MatchString(last) && listItem.MatchString(more) {
		return body + "\n" + more
	}
	return body + "\n\n" + more
}

func notesAppend(fs *flag.FlagSet) func(*app, []string) error {
	p := projectFlag(fs)
	return func(a *app, args []string) error {
		if err := needs(args, 0, 1); err != nil {
			return err
		}
		key, err := a.needProject(*p)
		if err != nil {
			return err
		}
		var more string
		if len(args) == 1 {
			more = args[0]
		} else if more, err = a.readFile("-"); err != nil {
			return err
		}
		if strings.TrimSpace(more) == "" {
			return usagef("the text to append is empty.")
		}
		// The text does not depend on the rest of the notes, so after a change by
		// someone else, it goes below that change.
		for try := 1; ; try++ {
			var n api.Notes
			if err := a.get(path("projects", key, "notes"), &n); err != nil {
				return err
			}
			err := a.api.do(a.ctx, http.MethodPut, path("projects", key, "notes"),
				api.SaveNotes{Body: joinNotes(n.Body, more), Version: n.Version}, &struct{}{})
			var e *apiError
			if errors.As(err, &e) && e.status == http.StatusConflict && try < 5 {
				continue
			}
			if err != nil {
				return err
			}
			return a.saved(key)
		}
	}
}

func notesTask(fs *flag.FlagSet) func(*app, []string) error {
	p := projectFlag(fs)
	version := fs.Int64("version", -1, "the version that you read, as a `NUMBER`")
	return func(a *app, args []string) error {
		if err := needs(args, 1, 0); err != nil {
			return err
		}
		lines, err := numbersOf(args)
		if err != nil {
			return err
		}
		key, err := a.needProject(*p)
		if err != nil {
			return err
		}
		if *version < 0 {
			return usagef("give --version. \"dk notes -n\" prints it with the text.")
		}
		var out api.Tasks
		if err := a.api.do(a.ctx, http.MethodPost, path("projects", key, "notes", "tasks"), api.MakeTasks{Lines: lines, Version: *version}, &out); err != nil {
			return err
		}
		return a.print(out, func() { a.printTasks(out.Tasks) })
	}
}

func export(a *app, args []string) error {
	if err := noArgs(args); err != nil {
		return err
	}
	res, err := a.api.send(a.ctx, http.MethodGet, "/export.json", nil)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	_, err = io.Copy(a.Stdout, res.Body)
	return err
}
