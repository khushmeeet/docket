# Docket

A personal task manager: the work of all your projects in one place. One Go binary
and PostgreSQL. The product spec is in `Docket product spec.md`.

This is step 3 of the release plan. Step 1 (Core) gave projects, tasks, statuses, types,
the sidebar, Now, Inbox, the project list, the task panel, the archive, new and edit
project, and the keyboard shortcuts. Step 2 gave the board: four columns by status at
`/p/KEY/board`, cards that drag to a different column, and the `h` and `l` keys. Step 3
adds the Notes page at `/p/KEY/notes`: one Markdown page for each project, where
`⌘Enter` makes a task from a line. Search and the command palette come in step 4.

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

## Build and deploy

```sh
GOOS=linux GOARCH=amd64 go build -o docket ./cmd/docket
```

The templates, CSS, JavaScript and icon are embedded, so the binary is the only file to copy.

## Data

- Export: `GET /export.json` (the link is at the foot of the Archive screen) gives all
  projects, tasks, checklists and notes as one JSON file.
- Backups: run `pg_dump` daily to a second disk or server, as the spec asks. Docket
  does not do this itself.

## Keys

| Key | Action |
| --- | --- |
| `j` `k` | Move the selection |
| `Enter` | Open the selected task |
| `s` / `t` | Status / type menu for the selected task; pick with the number keys |
| `f` | Set or remove the flag |
| `e` | Edit the open task, or the notes. In a task's edit mode, `Enter` adds a step, `Backspace` in an empty step removes it, `Esc` saves |
| `c` | New task |
| `h` / `l` | Move the selected card one column to the left / right (Board) |
| `⌘Enter` | Make a task from the selected line, or in edit mode the line with the cursor (Notes) |
| `v` | Next project view: list, board, notes |
| `r` | Restore the selected item (Archive) |
| `Esc` | Close the task panel, or a dialog |
| `⌘Enter` | Submit a dialog, or save the open task in edit mode |

## Layout

```
cmd/docket/          main: flags, migrations, HTTP server
internal/notes/      Notes Markdown: the lines that can become tasks, and the rewrite of a line
internal/store/      PostgreSQL: schema (migrations/), projects, tasks, notes, export
internal/server/     routes, page handlers, form actions, template helpers
web/templates/       html/template pages; layout.html and parts.html are shared
web/static/          bevel-0.7.0.css, docket.css, docket.js, icon.svg
docket-reference/    static reference screens from the design canvas
```

Every change is a plain form post that redirects back, so Docket works without
JavaScript. `docket.js` sends the same forms with `fetch`, swaps in the new page,
and adds the keyboard shortcuts, the drag on the board, and line selection on the notes.

## Tests

The tests need a PostgreSQL database that they can wipe:

```sh
createdb docket_test
DOCKET_TEST_DATABASE_URL=postgres://localhost/docket_test go test -p 1 ./...
```

`-p 1` runs the packages one after the other, because they share the database.
Without the variable, the database tests are skipped.
