# Docket: reference screens

Static HTML copies of the screens on the Task manager UI design canvas, on bevel.css 0.7.0.
Use them as the reference when you build the Go templates.

Open `index.html`, or any screen. The sidebar links move between screens.
The pages follow the system's light or dark setting, because bevel.css 0.7 does.

| File | What it is |
| --- | --- |
| `now.html` | Now: Doing and flagged tasks from all projects, with the All / Doing / Flagged filter |
| `inbox.html` | Inbox: tasks with the Inbox status from all projects, grouped by project in sidebar order |
| `project.html` | Project list (Nightlight) with the task panel open. The pencil by the key opens Edit project. |
| `board.html` | Board: four columns by status; drag a card to change its status |
| `notes.html` | Notes: product thinking; a line becomes a task with Make task |
| `search.html` | Search: results while you type, grouped by project, with All / Open / Done and archived matches behind Show |
| `archive.html` | Archive: archived projects, then tasks by month; Restore on the selected row or the row under the pointer |
| `new-project.html` | New project dialog over the Now screen: name, key (checked against every key in use, archived projects too), color |
| `edit-project.html` | Edit project dialog over the project list: name and color, the key locked, Archive project |
| `palette.html` | Command palette with quick add |
| `icon.svg` | The Docket icon, used in the sidebar and as the browser tab icon |
| `bevel-0.7.0.css` | bevel.css 0.7.0, unchanged, from github.com/khushmeeet/bevel.css |
| `docket.css` | Layout and parts that only Docket uses, on bevel's `--bv-` tokens. Unlayered, so it wins over bevel's layers. |
| `docket.js` | The interactive parts: filter, checklist, board drag, Make task, search as you type, Restore, the key check. Plain JavaScript. |

## What comes from bevel.css 0.7

- Buttons: `.btn`, `.btn-primary`, `.btn-small`. New task is the one primary button.
- Filters and view switches: `.btn-group`. The current one is pressed: `aria-pressed="true"` on buttons, `.active` on links.
- Task types: `.label-info` (Feature), `.label-success` (Enhancement), `.label-important` (Bug fix).
- Section labels with a count: `<h2>Doing <small>3</small></h2>`, bevel's dotted leader. Docket also adds `class="leader"`, so the leader holds where a template wraps the label in an element.
- Page titles: `<h1>Now <small>…</small></h1>`.
- Checklist: `.checkbox` with native inputs. Docket strikes through a checked line.
- Project progress: `.progress` with `.bar`, made 72 px wide.
- Command and search inputs: bevel's text input. Their labels are `.visually-hidden`.
- New project form: bevel's `label`, `fieldset` and `legend`, `.control-group`, `.help-block`, and `.control-group.error` for a key in use.
- The current sidebar item sinks in like bevel's navbar current link (`--bv-color-navbar-current`, `--bv-shadow-navbar-current`).

## What Docket adds in docket.css

- The app shell: sidebar, content, task panel.
- Task rows (`.task-row`; bevel's `.row` is a grid, so the name is different), cards, columns, note lines, chips, the palette.
- `.kbd` for keys. bevel.css 0.7 has no key style yet.
- Link underline off for rows, cards, sidebar items and chips, which are whole-area links.
- `mark` for search matches, and `[hidden]` that wins over Docket's own `display` rules. bevel.css 0.7 has neither.
- The New project dialog is a `div` over a scrim in these files. In the app, use `<dialog>` with `showModal()`: `docket.css` already styles its `::backdrop` the same way.

Notes:

- The data is sample data. In the app, the server fills it in.
- Keyboard shortcuts and the command palette are shown, not built.
- No web fonts, no CDN, no framework: the pages load only these files.
- Status icons and project dots use fixed colors that read in both themes.

## Using these in the Go app

- Put the files under `web/` in the repository and embed them with `embed.FS`, so the one binary serves everything.
- `bevel-0.7.0.css`, `docket.css`, `docket.js` and `icon.svg` go in `web/static/` as they are. To move to a newer bevel.css, add the new versioned file and change the one `<link>` in the layout template.
- Each page becomes an `html/template`: the sidebar is a shared template, and the sample rows, cards and note lines become `{{range}}` loops over data from PostgreSQL.
