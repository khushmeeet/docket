# Docket

A personal task manager: the work of all your projects in one place. One Go binary
and PostgreSQL. The product spec is in `Docket product spec.md`.

This is step 2 of the release plan. Step 1 (Core) gave projects, tasks, statuses, types,
the sidebar, Now, Inbox, the project list, the task panel, the archive, new and edit
project, and the keyboard shortcuts. Step 2 adds the board: four columns by status at
`/p/KEY/board`, cards that drag to a different column, and the `h` and `l` keys. Notes,
search and the command palette come in steps 3 and 4.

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
| `e` | Edit the open task. In edit mode, `Enter` adds a step, `Backspace` in an empty step removes it, `Esc` saves |
| `c` | New task |
| `h` / `l` | Move the selected card one column to the left / right (Board) |
| `v` | Next project view: list, board |
| `r` | Restore the selected item (Archive) |
| `Esc` | Close the task panel, or a dialog |
| `⌘Enter` | Submit a dialog |

## Layout

```
cmd/docket/          main: flags, migrations, HTTP server
internal/store/      PostgreSQL: schema (migrations/), projects, tasks, export
internal/server/     routes, page handlers, form actions, template helpers
web/templates/       html/template pages; layout.html and parts.html are shared
web/static/          bevel-0.7.0.css, docket.css, docket.js, icon.svg
docket-reference/    static reference screens from the design canvas
```

Every change is a plain form post that redirects back, so Docket works without
JavaScript. `docket.js` sends the same forms with `fetch`, swaps in the new page,
and adds the keyboard shortcuts and the drag on the board.

## Tests

The tests need a PostgreSQL database that they can wipe:

```sh
createdb docket_test
DOCKET_TEST_DATABASE_URL=postgres://localhost/docket_test go test -p 1 ./...
```

`-p 1` runs the packages one after the other, because they share the database.
Without the variable, the database tests are skipped.
