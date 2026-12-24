package cli

import (
	"flag"
	"fmt"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/khushmeeet/docket/internal/api"
)

const dateFormat = "2006-01-02"

// printTasks writes one line for each task: the ID, status, type and title, and then
// the marks that apply.
func (a *app) printTasks(tasks []api.Task) {
	w := tabwriter.NewWriter(a.Stdout, 0, 0, 2, ' ', 0)
	for _, t := range tasks {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", t.ID, t.Status, t.Type, t.Title+marks(t))
	}
	w.Flush()
}

func marks(t api.Task) string {
	var s string
	if t.Flagged {
		s += "  [flagged]"
	}
	if t.StepsTotal > 0 {
		s += fmt.Sprintf("  [%d/%d steps]", t.StepsDone, t.StepsTotal)
	}
	if t.ArchivedAt != nil {
		s += "  [archived " + date(*t.ArchivedAt) + "]"
	} else if t.ProjectArchived {
		s += "  [project archived]"
	}
	return s
}

func date(t time.Time) string { return t.Local().Format(dateFormat) }

func (a *app) printGroup(label string, tasks []api.Task) {
	fmt.Fprintf(a.Stdout, "%s (%d)\n", label, len(tasks))
	a.printTasks(tasks)
}

func (a *app) printTask(t api.TaskDetail) {
	fmt.Fprintf(a.Stdout, "%s  %s\n", t.ID, t.Title)
	fmt.Fprintf(a.Stdout, "status: %s  type: %s  flagged: %t\n", t.Status, t.Type, t.Flagged)
	fmt.Fprintf(a.Stdout, "created: %s  updated: %s", date(t.CreatedAt), date(t.UpdatedAt))
	if t.DoneAt != nil {
		fmt.Fprintf(a.Stdout, "  done: %s", date(*t.DoneAt))
	}
	if t.ArchivedAt != nil {
		fmt.Fprintf(a.Stdout, "  archived: %s", date(*t.ArchivedAt))
	}
	if t.ProjectArchived {
		fmt.Fprint(a.Stdout, "  project archived")
	}
	_, seq, _ := strings.Cut(t.ID, "-")
	fmt.Fprintf(a.Stdout, "\nurl: %s/p/%s/%s\n", a.api.base, t.Project, seq)
	if t.Body != "" {
		fmt.Fprintf(a.Stdout, "\n%s\n", t.Body)
	}
	if len(t.Checklist) > 0 {
		fmt.Fprintln(a.Stdout)
		a.printSteps(t)
	}
	if len(t.Images) > 0 {
		fmt.Fprintln(a.Stdout)
		a.printImages(t)
		fmt.Fprintf(a.Stdout, "To look at them: dk image get %s\n", t.ID)
	}
}

func (a *app) printImages(t api.TaskDetail) {
	fmt.Fprintf(a.Stdout, "Images (%d)\n", len(t.Images))
	for n, i := range t.Images {
		fmt.Fprintf(a.Stdout, "%d. %s  %s  %s\n", n+1, i.Name, i.Type, fileSize(i.Size))
	}
}

func fileSize(n int) string {
	if n < 1<<20 {
		return fmt.Sprintf("%d KB", (n+1023)>>10)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
}

func (a *app) printSteps(t api.TaskDetail) {
	fmt.Fprintf(a.Stdout, "Checklist (%d/%d)\n", t.StepsDone, t.StepsTotal)
	for i, s := range t.Checklist {
		box := " "
		if s.Done {
			box = "x"
		}
		fmt.Fprintf(a.Stdout, "%d. [%s] %s\n", i+1, box, s.Text)
	}
}

func (a *app) printProjects(ps []api.Project) {
	w := tabwriter.NewWriter(a.Stdout, 0, 0, 2, ' ', 0)
	for _, p := range ps {
		name := p.Name
		if p.ArchivedAt != nil {
			name += "  [archived " + date(*p.ArchivedAt) + "]"
		}
		fmt.Fprintf(w, "%s\t%d open\t%d done\t%s\n", p.Key, p.Open, p.Done, name)
	}
	w.Flush()
}

const helpHead = `dk works with Docket, a task manager: projects, tasks and notes.

Usage: dk COMMAND [ARGUMENTS] [FLAGS]

A task ID is a project key and a number, for example NL-14.
Statuses: inbox (new, not sorted), todo, doing, done.
Types: feature, enhancement, bugfix (or bug).

Commands:
`

const helpFoot = `
Flags for all commands (flags can be anywhere on the line):
  --json            print JSON
  --server ADDRESS  the Docket server

Environment:
  DOCKET_URL      the server address (default: the one from "dk config server",
                  or ` + defaultServer + `)
  DOCKET_PROJECT  the key of the project to use when there is no -p

Usual work on a task:
  dk list -p NL                    find work
  dk show NL-14                    read the task
  dk image get NL-14               save its images as files, to look at them
  dk status NL-14 doing            start it
  dk step check NL-14 1            mark a step as done
  dk edit NL-14 --append "..."     record what you found
  dk status NL-14 done             finish it

Long text: use --body-file - (or --append-file -) and send the text on stdin.
Text that starts with a dash: put -- before it.

Exit codes: 0 success, 1 error, 2 bad command line, 3 not found,
4 refused by Docket, 5 the notes changed after you read them.
"dk help COMMAND" gives the flags of a command.
`

func (a *app) printHelp() {
	fmt.Fprint(a.Stdout, helpHead)
	w := tabwriter.NewWriter(a.Stdout, 0, 0, 2, ' ', 0)
	for _, c := range commands {
		if !c.off() {
			fmt.Fprintf(w, "  %s\t%s\n", c.usage(), c.short)
		}
	}
	w.Flush()
	fmt.Fprint(a.Stdout, helpFoot)
}

func (a *app) help(args []string) error {
	if len(args) == 0 {
		a.printHelp()
		return nil
	}
	if cmd, rest := find(args); cmd != nil && len(rest) == 0 {
		if cmd.off() {
			return cmd.offError()
		}
		a.printCommandHelp(cmd)
		return nil
	}
	return unknown(args)
}

func (a *app) printCommandHelp(c *command) {
	fmt.Fprintf(a.Stdout, "Usage: dk %s [FLAGS]\n\n%s.\n", c.usage(), c.short)
	if c.long != "" {
		fmt.Fprintf(a.Stdout, "%s\n", c.long)
	}
	fs := newFlagSet()
	c.setup(fs)
	a.globalFlags(fs)
	fmt.Fprintln(a.Stdout, "\nFlags:")
	fs.VisitAll(func(f *flag.Flag) {
		if f.Usage == "" { // a flag that is off
			return
		}
		value, usage := flag.UnquoteUsage(f)
		dash := "--"
		if len(f.Name) == 1 {
			dash = "-"
		}
		fmt.Fprintf(a.Stdout, "  %s\n      %s\n", strings.TrimSpace(dash+f.Name+" "+value), usage)
	})
}
