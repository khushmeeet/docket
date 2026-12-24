# Docket

A personal task manager: the work of all your projects in one place. One Go binary
and PostgreSQL. The product spec is in `Docket product spec.md`.

This is step 4 of the release plan, the last one of version 1. Step 1 (Core) gave projects, tasks, statuses, types,
the sidebar, Now, Inbox, the project list, the task panel, the archive, new and edit
project, and the keyboard shortcuts. Step 2 gave the board: four columns by status at
`/p/KEY/board`, cards that drag to a different column, and the `h` and `l` keys. Step 3
adds the Notes page at `/p/KEY/notes`: one Markdown page for each project, where
`⌘Enter` makes a task from a line. Step 4 adds the Search screen and the command palette.

## Notes

- Each paragraph and list item is a line that can become a task. Headings, code and
  tables cannot.
- A new task goes into Inbox with the line's text as its title. `#bug` (or `#bugfix`),
  `#enhancement` and `#feature` set the type and leave the line. Docket writes the task
  ID at the end of the line, for example `[NL-11]`, which shows as a chip with the task's
  status. The line is grey when the task is done.
- In edit mode, `⌘Enter` saves the text and makes a task from the line with the cursor.
- A change carries the version of the notes that the page showed. If the notes changed
  since, in another tab for example, Docket refuses it rather than overwrite them.
- A new project opens on its Notes page.

A task ID in square brackets, for example `[NL-11]`, also shows as a chip in a task's
description.

## Edit a task

The edit form carries the version of the title, the description and the steps that it
showed. If one of them changed since, for example through `dk`, Docket refuses the save
and the typed text stays on the page. A change of the status, the type, the flag or a
done step does not stop a save. `Esc` with nothing changed only closes the form.

## Images of a task

The task panel shows the images of a task. To add some, use the Add images button, paste
(for example a screenshot), or drop files on the panel. This also works in edit mode: the
images show after you save or cancel. A click opens an image over the page, and `Esc` or Close
closes it; ⌘-click opens it in a new tab. The × removes it, and it cannot be put back.

An image is a PNG, JPEG, GIF or WebP file of 500 KB or less. The web page and `dk image add`
shrink a larger one before they send it: it becomes a WebP or a JPEG of lower quality, with
fewer pixels if it needs that to fit. They refuse a large GIF or other moving image, which would lose its
motion. The server itself does not shrink, so it refuses a larger image from the API, or from a
browser without JavaScript. Docket looks at the data and not at the file name to find the type. The images are in PostgreSQL, so a `pg_dump` backup has
them. They stay with a task that moves to a different project.

Coding agents get them with `dk image get`, see below.

## Move a task to a different project

`p`, or the Project button in the task panel, moves a task. It gets the next number of
its new project, so `NL-14` becomes `HR-3`, and keeps everything else. The old ID stops
working: links and notes that name it no longer find the task. The number is not used again.

## Search

- `/` or the Search button opens `/search`. Results show while you type: each word
  matches the start of a word in a title or description, as typed (`in` finds
  `invite`). PostgreSQL full-text search also matches other forms of a word: `guests`
  finds `guest`. A task ID such as `NL-14` finds that task, also when it is archived.
- Results are in groups by project, in sidebar order, open tasks first. A title match is
  marked; a match only in the description shows those words below the title.
- All / Open / Done filter by status. Archived tasks, and the tasks of archived projects,
  are counted below the results; Show adds them with the Archived label.
- `↑` `↓` move, `Enter` opens the task in its project list, `Esc` goes back to the
  screen you came from.

## Command palette

`⇧⌘P` or `⌘K` (`Ctrl Shift P` or `Ctrl K` elsewhere) opens it with all commands. It is also
the only way to make tasks and projects:

- **New task** (the button, `c`, or + Add task on the board) opens it for a new task, with
  a hint; it has only the new task.
- **New project** (the + next to Projects, or the New project command) opens it for a new
  project. Type the name; the key comes from the name, or put it in brackets:
  `Nightlight (NL)`. The project gets the next free color; Edit project changes it.
- `Backspace` in the empty box goes back to all commands.

With all commands, one text box does this:

- **Quick add.** `hr fix log tailing #bug` makes a task in the project with key HR
  (capitals do not matter), type Bug fix, in Inbox. `#feature`, `#enhancement`,
  or `#bug` / `#bugfix` can be anywhere in the line. With no key, the task goes
  into the open project, or else the first project. `Tab` puts the next project key at the
  start of the line (`Shift Tab` the one before). The page notes the new task's ID.
- **Go to** finds views, projects (also archived ones) and tasks; there is also a search
  for the words. **Commands**: New project, and on a project screen Archive project.
- `↑` `↓` choose, `Enter` runs, `Esc` closes. `Enter` goes to the task when the line is a
  task ID, also before the list shows the task (with no such task, it searches); it
  makes the task when the line has a key or a tag; otherwise it runs
  the first view, project or command whose name matches, or else makes the task. A
  command runs only by its own name: `nl` goes to Nightlight, never archives it.

The New task and New project dialogs are still there for use without JavaScript.

## Run

```sh
createdb docket
go run ./cmd/docket -db postgres://localhost/docket
```

Then open http://127.0.0.1:8080. The binary applies its schema changes when it starts.

| Flag | Environment | Default |
| --- | --- | --- |
| `-db` | `DATABASE_URL` | `postgres://localhost/docket` |
| `-addr` | `DOCKET_ADDR` | `127.0.0.1:8080` |
| `-hosts` | `DOCKET_HOSTS` | none |

Docket has no sign-in. By default it listens on localhost only. On hearth, give the
Tailscale address, for example `-addr 100.x.y.z:8080`. Forms posted from other sites
are refused.

Docket also answers only to host names it knows: `localhost`, `127.0.0.1`, `::1` and
the host in `-addr`. This stops other sites from reaching it through DNS rebinding. To
open it by its Tailscale name, list the names, for example
`-hosts hearth,hearth.tail1234.ts.net`. Any other name gets 421 Misdirected Request.

## Command line (dk)

`dk` does in a terminal what the web pages do. It is mainly for coding agents such as
Claude Code. It talks to a running Docket server over HTTP, so it needs no database access.

```sh
go install ./cmd/dk
dk config server http://docket-tasks.flycast   # only if it is not http://127.0.0.1:8080
dk help
```

`dk config server` saves the address in `~/.config/docket/config.json` (or in
`$XDG_CONFIG_HOME/docket`), so you do it once. `dk config` shows the server that `dk` uses
and where that is set. For a different server, `--server` goes first, then `DOCKET_URL`,
then the saved address.

| Environment | Use | Default |
| --- | --- | --- |
| `DOCKET_URL` | The address of the server | the saved address, or `http://127.0.0.1:8080` |
| `DOCKET_PROJECT` | The project key when a command has no `-p` | none |

```sh
dk list -p NL                                  # the open tasks of a project
dk show NL-14                                  # a task, its description and checklist
dk add "Fix log tailing" -p HR --type bug --step "Write a test"
dk status NL-14 doing
dk step check NL-14 1
dk edit NL-14 --append "The watcher drops events."
dk image get NL-14                             # save its images as files, and print their paths
dk image add NL-14 after.png                   # add an image
dk notes -n -p NL                              # the notes, with line numbers and the version
dk notes task 3 4 --version N -p NL            # make tasks from lines 3 and 4
```

- Output is one short line for each task. `--json` gives JSON, also after a change.
- `dk edit` changes only the parts that it names, so it keeps what someone else changed
  in the other parts.
- `dk show` lists the images of a task. `dk image get NL-14` saves all of them, and
  `dk image get NL-14 2` only the second one, in a new temporary directory or in `--dir`. It
  does not write over a file. `dk` cannot remove an image; the web pages can.
- A title is used as typed: `#bug` in it stays text. Use `--type bug`.
- `dk notes task` needs the version from `dk notes`. If the notes changed since, Docket
  refuses the change (exit code 5).
- Docket keeps no old versions, so what replaces text is off for now: `dk edit` with
  `--title`, `--body` or `--body-file`, and `dk notes save`. Use the web pages for that. To
  turn it on, set `replaceText` to true in `internal/cli/commands.go` and install `dk` again.
- Exit codes: 0 success, 1 error, 2 bad command line, 3 not found, 4 refused by Docket,
  5 the notes changed.

To tell an agent about it, put this in the `CLAUDE.md` of a project, with the correct key:

```md
Tasks for this project are in Docket, project NL. Use the `dk` command (`dk help`).
Before you work on a task, run `dk show ID` and `dk status ID doing`. If it has images, run
`dk image get ID` and read the files. Check off its steps as
you finish them. Record findings with `dk edit ID --append`. When it is complete, run
`dk status ID done`. Add bugs that you find on the way with `dk add`.
```

The server side is a JSON API under `/api/`, with the same Host check and cross-site
protection as the pages. Like the pages, it has no sign-in: who can reach the server can
use it.

## Build and deploy

```sh
GOOS=linux GOARCH=amd64 go build -o docket ./cmd/docket
```

The templates, CSS, JavaScript and icon are embedded, so the binary is the only file to copy.

## Data

- Export: `GET /export.json` (the Export all data link is at the bottom of the sidebar) gives all
  projects, tasks, checklists and notes as one JSON file. It names the images and gives their
  addresses, but does not have the image files: a `pg_dump` backup has them.
- Backups: run `pg_dump` daily to a second disk or server, as the spec asks. Docket
  does not do this itself.

## Keys

| Key | Action |
| --- | --- |
| `j` `k` | Move the selection |
| `Enter` | Open the selected task in the task panel, on the same screen |
| `s` / `t` / `p` | Status / type / project menu for the selected task; pick with the number keys |
| `f` | Set or remove the flag |
| `e` | Edit the open task, or the notes. In a task's edit mode, `Enter` adds a step, `Backspace` in an empty step removes it, `Esc` saves |
| `c` | New task: opens the command palette |
| `⇧⌘P` or `⌘K` | Command palette |
| `/` | Search |
| `h` / `l` | Move the selected card one column to the left / right (Board) |
| `⌘Enter` | Make a task from the selected line, or in edit mode the line with the cursor (Notes) |
| `v` | Next project view: list, board, notes |
| `r` | Restore the selected item (Archive) |
| `Esc` | Close the task panel, a dialog or the palette; on Search with no task open, go back |
| `⌘Enter` | Submit a dialog, or save the open task in edit mode |

## Layout

```
cmd/docket/          main: flags, migrations, HTTP server
cmd/dk/              main of the dk command
internal/api/        the JSON types that the server and dk exchange
internal/cli/        the dk command: commands, output, HTTP client
internal/notes/      Notes Markdown: the lines that can become tasks, and the rewrite of a line
internal/quick/      The quick-add line of the command palette
internal/store/      PostgreSQL: schema (migrations/), projects, tasks, notes, search, export
internal/server/     routes, page handlers, form actions, the JSON API, template helpers
web/templates/       html/template pages; layout.html and parts.html are shared
web/static/          bevel-0.7.0.css, docket.css, docket.js, icon.svg
docket-reference/    static reference screens from the design canvas
```

Every change is a plain form post that redirects back, so Docket works without
JavaScript. `docket.js` sends the same forms with `fetch`, swaps in the new page,
and adds the keyboard shortcuts, the drag on the board, line selection on the notes,
search as you type, and the command palette.

## Tests

The tests need a PostgreSQL database that they can wipe:

```sh
createdb docket_test
DOCKET_TEST_DATABASE_URL=postgres://localhost/docket_test go test -p 1 ./...
```

`-p 1` runs the packages one after the other, because they share the database.
Without the variable, the database tests are skipped.
