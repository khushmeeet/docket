# Docket: product spec

Dec 18, 2026 · @Khushmeet Singh

## About this document

This document is the product specification for Docket, a personal task manager. It gives the functions, screens, visual design, and technical design of version 1.

The text uses ASD-STE100 Simplified Technical English. Sentences are short, verbs are active, and each word has one meaning. The [Task manager UI](https://claude.ai/artifact/UGnJeW2sZ9RpTcyZmh3obB) design canvas shows all the screens that this document refers to.

## Overview

Docket is a web application that keeps the work of all the personal projects of the user in one place. It is similar to Linear, but it has fewer functions.

A docket is a list of things to deal with, in order. The name tells what the product does.

The user works on many projects at the same time, for example Nightlight, hearth, and bevel.css. The work for each project is in a different place. Because of this, it is difficult to see all the work that is in progress now.

The user has two purposes for Docket:

- To plan what a product must do, and to make tasks from the plan.
- To record the bugs that the user finds, as tasks.

Version 1 has these goals:

- Show all the work that is in progress, from all projects, on one screen.
- Give each project a Notes page for plans and ideas, and let the user make a task from a line of the notes.
- Let the user add a task with one keyboard shortcut, from all screens.
- Let the user do all actions with the keyboard.
- Show the content first, with a small number of controls.
- Use few server resources and little maintenance.

## Users and scope

Version 1 is for one user: the person who operates the server. There are no accounts, no teams, and no shared projects.

The user opens Docket in a desktop browser. The layout must also work on a phone screen. There is no separate mobile application.

Version 1 includes these parts:

- Projects and tasks, with four statuses and three types
- The sidebar, the Now screen, the project list, the board, the notes, and the task panel
- The command palette, with search and quick add
- Keyboard shortcuts for all actions
- An archive for old tasks and projects

The section “Not in version 1” gives the functions that version 1 does not include.

## Concepts and data model

Docket has two main objects: projects and tasks. Each task is in one project and has one status.

| Term | Meaning |
| --- | --- |
| Project | A group of tasks for one area of work, for example Nightlight. A project has a name, a key, and a color. The key has 2 to 4 capital letters or digits and starts with a letter, for example NL. |
| Task | One item of work. A task has a title, a type, a description, a status, and a checklist. |
| Task ID | The project key and a number, for example NL-14. The number increases by 1 for each new task in the project. The ID changes only when the task moves to a different project. |
| Type | The kind of work in a task: Feature, Enhancement, or Bug fix. Each task has one type. |
| Status | The state of a task. There are four statuses: Inbox, To do, Doing, and Done. |
| Notes | One Markdown page for each project, for plans, ideas, and bugs. A line in the notes can become a task. |
| Flag | A mark that puts a task on the Now screen, also when the task is not in Doing. |
| Checklist | A list of small steps in a task. Each step is done or not done. |
| Archive | A place for old tasks and projects. Archived items do not show on the main screens. The user can move them back. |

### Statuses

| Status | Meaning |
| --- | --- |
| Inbox | A new task or idea that the user did not sort. |
| To do | A task that the user will do. |
| Doing | A task that the user does now. |
| Done | A task that is complete. |

The usual path of a task is Inbox, To do, Doing, and Done. The user can change a task from any status to any other status with the s key.

*Diagram: The usual path of a task is Inbox, To do, Doing, Done (status flow · 4 statuses)*

A task can also move back, for example from Doing to To do.

### Move to a different project

The user can move a task to a different project, for example when quick add put it in the incorrect one.

- The task gets a new ID: the next number of the new project. For example, NL-14 becomes HR-3.
- The title, the type, the description, the status, the flag, and the checklist do not change.
- The old ID stops working. Links and notes that contain it do not change, and do not find the task. Docket does not use the old number again.
- If the task moves back, it gets a new number.
- A task cannot move to an archived project.

### Types

| Type | Meaning | Label color |
| --- | --- | --- |
| Feature | A new function in a project. | Blue |
| Enhancement | A change that makes a function better. | Green |
| Bug fix | A repair of a function that does not work correctly. | Red |

A new task has the type Feature if the user does not set a different type.

## Screens

Docket has one window. The sidebar is on the left and the content is on the right. The sidebar is the same on all screens.

### Sidebar

The sidebar has a warm grey background and goes from the top to the bottom of the window. It has these items, from top to bottom:

- The Docket icon and name. A click on the name opens the Now screen.
- The New task button and the Search button, each with its keyboard shortcut.
- Views: Inbox, Now, and Archive. Inbox and Now show their number of open tasks. Archive shows the number of items on the Archive screen: archived projects, and tasks archived alone.
- Projects: each project shows its color dot, its name, and its number of open tasks. The + button next to Projects opens the command palette for a new project.

The selected view or project has a raised background.

### Task rows

All lists use the same row. A row shows the status icon, the task ID, the title, and the details on the right.

- The type shows as a small label at the right end of the row. Each type has its own color: blue for Feature, green for Enhancement, and red for Bug fix. All labels have the same width, so they align in one column.
- A flag icon shows when the task has a flag.
- The selected row has a light blue background. This is the keyboard cursor.

### Now

The Now screen is the first screen that the user sees. It shows the tasks in Doing and the tasks with a flag, from all projects.

- A filter at the top has three options: All, Doing, and Flagged.
- The list has two groups, Doing and Flagged. Each group shows its number of tasks. A group with no tasks does not show, unless the filter is set to it.
- Each row also shows the project name and its color dot.
- Enter or a click on a task opens it in the task panel, on this screen. The filter and the scroll position stay.
- At the bottom, one line shows the keyboard shortcuts for the screen.

### Inbox

The Inbox screen shows the tasks with the Inbox status, from all projects. It uses the layout of the Now screen.

- The tasks are in groups, one group for each project, in the order of the sidebar. Each group shows its number of tasks.
- There is no filter. Each row shows the status, the task ID, the title, and the type.
- The user sorts each task with the keys: s changes the status, t changes the type, p changes the project, and f sets the flag.
- Enter or a click on a task opens it in the task panel, on this screen.
- A task that leaves the Inbox status leaves the list. If it is open, the task panel keeps it open, and the keys still change it. From there, j goes to the next task.

### Project list

The project list shows all the open tasks of one project.

- The header shows the project name, the key, the number of open and done tasks, and a progress bar.
- A switch at the right of the header changes between List, Board, and Notes.
- The groups are in this order: Inbox, Doing, and To do.
- Done tasks do not show as rows. One line gives their number and a Show link.
- A click on a row opens the task in the task panel.

### Board

The board shows the tasks of one project in columns.

- There are four columns: Inbox, To do, Doing, and Done. The columns go from the top to the bottom of the window.
- A card shows the task ID, the title, and the type. It also shows the flag and the checklist progress, for example 2/4, when the task has them.
- The user drags a card to a different column to change its status. The column under the card becomes light blue.
- The h and l keys move the selected card one column to the left or right.
- The Done column shows the three most recent tasks and the number of earlier tasks.
- The Inbox column has an Add task link.

### Notes

Each project has one Notes page. The user writes plans, ideas, and bugs on it, and makes tasks from its lines.

- The page is Markdown. It shows as formatted text. The e key opens the Markdown source so that the user can change it.
- To make a task from a line, the user puts the cursor on the line and presses ⌘Enter. The selected line has a light blue background and a Make task button.
- The new task goes into Inbox. The text of the line becomes the title of the task.
- A type tag in the line, for example #bug, sets the type of the task. Docket then removes the tag from the line.
- Docket writes the task ID at the end of the line, for example \[NL-11\]. The page shows the ID as a chip with the status icon of the task.
- When the task is done, the line has grey text.
- A click on a chip opens the task in the task panel, next to the notes. The e key then edits the task.

### Task panel

The task panel opens at the right of the screen that the user is on: Now, Inbox, the project list, the board, the notes, Search, or Archive. The screen does not change. The panel has a fixed width of approximately 400 px and goes from the top to the bottom of the window.

- The top line shows the task ID and a Close button.
- Under it are the title, a Status button, a Type button, and a Project button. The Project button moves the task to a different project. The panel then shows the task in that project.
- The description is under the buttons. It uses Markdown. It has a maximum of 50,000 characters. A task ID in square brackets, for example \[NL-11\], shows as a chip, as in the notes. A click on the chip opens the task. On the project list and the board, it opens the project list of that task. On the other screens, it opens in the same panel.
- The checklist is under the description. A click on a box marks the step as done. The task row shows the progress, for example “2 of 4”.
- The e key starts edit mode for the title, the description, and the checklist. In edit mode, Enter at the end of a step adds a step below it. Backspace in an empty step removes the step. Esc ends edit mode.
- The bottom line stays at the bottom of the panel. It shows the keyboard shortcuts and the Archive button.

The panel has no activity log and no Flag button. The user sets the flag with the f key.

### Search

The user opens search with the Search button or the / key. Search finds tasks by the words in their titles and descriptions.

- Results show while the user types.
- The results are in groups, one group for each project. In each group, open tasks are first.
- A match in the title is highlighted. If the match is only in the description, a line below the title shows the matching words.
- The All, Open, and Done buttons filter the results by status.
- Search does not show archived tasks. A line below the results shows how many archived tasks match. Show adds them to the results, with the Archived label. The tasks of an archived project count as archived tasks.
- Enter or a click on a result opens the task in the task panel, on this screen. The cursor then leaves the search box, so the keys change the task. The / key goes back to the box.
- A new search or a different filter closes the task. The search box is off while a task is in edit mode.
- Esc closes the open task. If no task is open, Esc goes back to the previous screen.

### Archive

The Archive screen shows the archived projects and tasks. Docket does not delete them.

- Archived projects are at the top. Each row shows the color dot, the key, the name, the number of tasks, and the date of the archive.
- Archived tasks are in groups by the month of the archive. The newest month is first.
- The Restore button shows on the selected row and on the row below the pointer. The r key restores the selected item.
- Enter or a click on a task opens it in the task panel, on this screen.
- A restored task goes back to its project, with the status that it had. A restored project goes back to the sidebar, with its tasks. Tasks that the user archived alone before stay in the archive.
- When the user archives a project, its tasks also go out of the main screens. The task count of an archived project does not include the tasks that the user archived alone.

### New project

The + button next to Projects in the sidebar opens the command palette for a new project, with the label New project and a hint. The New project command in the palette does the same. The user types the name, and Enter makes the project.

- Docket makes the key from the name. To choose the key, the user puts it in brackets after the name, for example `Nightlight (NL)`. The palette shows the key before Enter, and says when the key is in use or not correct.
- The project gets the first of the eight colors that no project in the sidebar has. Edit project changes it.
- Without JavaScript, the + button opens the New project dialog, with the fields below.

- Name: the name of the project.
- Key: 2 to 4 letters or digits. The first character is a letter. Docket keeps the key in capitals. It makes the key from the name, and the user can change it. Task IDs and quick add use the key, for example DK-1 and `dk fix login`.
- If a different project uses the key, also an archived project, the dialog shows an error, and the user cannot create the project.
- Keys of archived projects stay in use, because a restored project needs its key. The database also keeps each key unique.
- The key cannot change after the project has its first task. Because of this, the task IDs and the task links in notes stay correct.
- Color: one of eight colors. The color shows as the dot in the sidebar and in task rows.
- Create project (⌘Enter) makes the project and opens its Notes page. Esc or Cancel closes the dialog.

### Edit and archive a project

The Edit button in the project header opens the Edit project dialog. It is the New project dialog, with the values of the project.

- The user can change the name and the color.
- After the project has its first task, the key is locked. The help text below the key says why.
- The Archive project button in the dialog archives the project. The command palette also has the Archive project command, for the open project.
- When the user archives a project, Docket sets the archive date on the project only. The tasks of the project do not show on the main screens. Search counts them as archived tasks.
- A task that the user archived alone stays archived when its project comes back.

### Command palette

The user opens the command palette with ⌘K or ⇧⌘P. One text box has two functions: it runs commands and it adds tasks.

The New task button, the c key, and Add task on the board open the palette for a new task: it shows the label New task and a hint, and has only the new task. The + button next to Projects opens it for a new project. Backspace in the empty text box goes back to all commands. The palette is the only dialog to make tasks and projects; the dialogs stay only for use without JavaScript.

- The results have two groups: Create and Go to.
- Go to finds tasks, projects, and views.
- The commands include New project and Archive project. Archive project acts on the open project.
- The up and down arrow keys select a result. Enter runs it. Esc closes the palette.
- The Tab key selects the project for a new task.

## Keyboard shortcuts and quick add

The user must be able to do all actions with the keyboard. Each screen shows its main shortcuts in one line at the bottom.

| Key | Action | Where |
| --- | --- | --- |
| c | Add a new task | All screens |
| / | Search | All screens |
| ⌘K | Open the command palette | All screens |
| j, k | Move the selection down or up | Lists, notes |
| s | Change the status of the selected task | Lists, board, task panel |
| t | Change the type of the selected task | Lists, board, task panel |
| p | Move the selected task to a different project | Lists, board, task panel |
| f | Set or remove the flag | Lists, board |
| e | Edit the open task or the notes | Task panel, notes |
| ⌘Enter | Make a task from the selected line | Notes |
| h, l | Move the selected card one column to the left or right | Board |
| v | Move to the next view: list, board, notes | Project screens |
| r | Restore the selected item | Archive |
| Enter | Open the selected task, or run the selected command | Lists, command palette |
| Esc | Close the task panel or the command palette | Task panel, command palette |

### Quick add

The user adds a task from the command palette in one line. The line starts with a project key, then the title.

```
hr fix log tailing #bug
```

- The project key, for example `hr`, puts the task in that project. Capitals do not matter: hr finds HR.
- With no project key, the task goes into the open project. If no project is open, it goes into the first project in the sidebar.
- `#feature`, `#enhancement`, or `#bug` sets the type. With no type, the task is a Feature.
- The new task goes into Inbox, with no flag. The f key sets the flag.

## Visual design

Docket uses bevel.css 0.7.0, the CSS library for all the personal applications of the user. The main rule is: only controls have depth, and content is flat. The colors follow the light or dark setting of the system.

The app icon is a raised warm tile with a white card on it. The first line of the card has a blue checked box. The browser tab and the sidebar use a simpler version of the same icon.

- The page is white. Text is near-black. Lines between items are warm grey.
- One blue color shows the main action and the selection.
- Buttons, the selected sidebar item, the selected filter option, and board cards are raised. Rows and text are flat.
- Docket uses system fonts only. It loads no fonts or files from other servers.
- Controls are 30 px high and rows are 36 px high. On touch screens, controls are 40 px and rows are 44 px.
- Icons are thin line icons. Docket uses no emoji.

| Use | Color (light theme) |
| --- | --- |
| Text | #26221d |
| Secondary text | #726b61 |
| Control border | #d6cfc3 |
| Lines between items | #ece7de, #f3efe8 |
| Sidebar background | #f7f3ed |
| Main action and checked box | #1a5ae0 |
| Selected row | #f3efe8, with a 2 px #1a5ae0 line at the left |
| Feature label: text, background | #1a5ae0, #f2f7ff |
| Enhancement label: text, background | #22663a, #e6f4e8 |
| Bug fix label: text, background | #a12a1c, #fde6e2 |
| Inbox status, dashed blue ring | #5f9ff0 |
| To do status, grey ring | #a89f90 |
| Doing status, half-filled amber circle | #d99a22 |
| Done status, green | #4fa864 |

## Technical design

Docket is one Go binary that serves the full product. The HTML templates, CSS, JavaScript, and icons are in the binary, so there is nothing else to deploy. All data is in PostgreSQL.

| Part | Design |
| --- | --- |
| Server | One Go binary with the standard HTTP server and html/template. The templates, CSS, JavaScript, and icons are embedded in the binary with embed.FS. |
| Pages | The server makes the HTML. One small JavaScript file controls the keyboard shortcuts, the drag on the board, and the command palette. There is no JavaScript framework. |
| Styles | A copy of bevel.css with its version in the file name, for example bevel-0.7.0.css. One small file, docket.css, holds the styles that only Docket uses. |
| Data | PostgreSQL. The binary applies its schema changes (migrations) when it starts. |
| Search | PostgreSQL full-text search: a tsvector column with a GIN index on the task titles and descriptions. |
| Hosting | Fly.io, on a private address only. The app has no public IP address. Access is through the Fly private network (WireGuard). Version 1 has no sign-in. The binary can also run on a home server behind Tailscale. |

### Database tables

```sql
CREATE TYPE task_type   AS ENUM ('feature', 'enhancement', 'bugfix');
CREATE TYPE task_status AS ENUM ('inbox', 'todo', 'doing', 'done');

CREATE TABLE projects (
  id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  key         text NOT NULL UNIQUE CHECK (key ~ '^[A-Z][A-Z0-9]{1,3}$'),          -- for example NL
  name        text NOT NULL,
  color       text NOT NULL,
  next_seq    integer NOT NULL DEFAULT 1,
  archived_at timestamptz
);

CREATE TABLE tasks (
  id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  project_id  bigint NOT NULL REFERENCES projects (id),
  seq         integer NOT NULL,              -- NL-14 has seq 14
  title       text NOT NULL,
  type        task_type NOT NULL DEFAULT 'feature',
  body        text NOT NULL DEFAULT '',      -- Markdown
  status      task_status NOT NULL DEFAULT 'inbox',
  flagged     boolean NOT NULL DEFAULT false,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  done_at     timestamptz,
  archived_at timestamptz,
  search      tsvector GENERATED ALWAYS AS
                (to_tsvector('english', title || ' ' || body)) STORED,
  UNIQUE (project_id, seq)
);
CREATE INDEX tasks_search_idx ON tasks USING gin (search);

CREATE TABLE checklist_items (
  id       bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  task_id  bigint NOT NULL REFERENCES tasks (id) ON DELETE CASCADE,
  position integer NOT NULL,
  text     text NOT NULL,
  done     boolean NOT NULL DEFAULT false
);

CREATE TABLE notes (
  project_id bigint PRIMARY KEY REFERENCES projects (id),
  body       text NOT NULL DEFAULT '',       -- Markdown, task IDs as [NL-11]
  updated_at timestamptz NOT NULL DEFAULT now()
);
```

The server gives a new task its number and increases `next_seq` in one statement:

```sql
UPDATE projects SET next_seq = next_seq + 1 WHERE id = $1 RETURNING next_seq - 1;
```

Because of this, two new tasks cannot get the same number. The Done column uses `done_at` to find the most recent tasks.

The notes table keeps one Markdown text for each project. A task ID in the text, for example \[NL-11\], connects a line to its task. Because of this, there is no separate table for links.

## Non-functional requirements

Docket must be fast, it must be accessible, and it must keep the data safe. It must also use few resources.

### Speed

- The server must send a page in less than 100 ms with 10,000 tasks in the database.
- A keyboard action must show its result in less than 100 ms.
- Search must show results while the user types.

### Accessibility

- All functions must work with the keyboard only.
- Text contrast must be a minimum of 4.5:1, as WCAG 2.2 AA specifies.
- Controls must be real buttons and links. A button with only an icon must have a text label for screen readers.
- The drag on the board must have a keyboard alternative: the h and l keys.
- When the operating system asks for reduced motion, Docket must stop all animations.

### Data safety

- Docket does not delete tasks or projects. The Archive button moves them out of the main screens.
- Docket does not archive done tasks automatically. The user archives them.
- Notes do not save over a change from a different tab. A task has no such check: the last save stays.
- A daily pg\_dump backup must copy the database to a second disk or server.
- The user must be able to export all data to one JSON file.

### Resources

- Docket must run as one binary. The only other service it uses is PostgreSQL.
- Docket must send no requests to other servers.
- Docket must run on a small home server together with other applications.

## Not in version 1

Version 1 does not include these functions. This keeps the product small and simple.

- Accounts, teams, and shared projects
- A mobile application
- Due dates, notifications, and reminders
- Tasks that repeat
- Sub-tasks. Use the checklist.
- Labels, priorities, and estimates
- Cycles and roadmaps
- An activity log
- Comments and file attachments
- Connections to other tools

## Release plan

Version 1 comes in four steps. Each step gives a product that the user can use every day. There are no dates yet.

1. Core: projects, tasks, statuses, types, the sidebar, the Now screen, the project list, the task panel, the Inbox screen, the archive, new and edit project, and the keyboard shortcuts. Until step 4, the c key opens a small form with the project, the title, and the type.
2. Board: the board view, the drag of cards, and the h and l keys.
3. Notes: the Notes page, and ⌘Enter to make tasks from lines.
4. Command palette and search: the Search screen, quick add, Go to, and the project commands.

After version 1, these items are possible:

- A small command-line tool to add tasks from the terminal, for example `docket add hr "fix log tailing"`.
- A git hook that moves a task to Done when a commit message says “fixes NL-14”.
- A move of the Docket tables into their own schema in the personal Postgres database, if that project starts.

## Decisions

These questions were open before version 1. They now have answers.

- Hosting: Fly.io on a private address, with no sign-in.
- A task with no project key goes into the open project, or else into the first project.
- A new task with no type is a Feature.
- `#bug` stays in quick add. `!now`, which set the flag, is removed. It can come back later if the user needs it.
- Done tasks do not move to the archive automatically. The user archives them.
- The order of the projects in the sidebar is the order in which the user made them. The user cannot change it.
- A task can move to a different project. It gets a new ID, and the old ID stops working.

## Open work

- [x] Measure the speed with 10,000 tasks. See “Speed”. Measured on 2026-12-21 on a Mac (M3 Pro) with a local database; not on Fly.io or Neon.
  - Pages: the server sent each page in 70 ms or less.
  - Keyboard, with 12% of the tasks open: each action showed its result in 62 ms or less.
  - Keyboard, with 65% of the tasks open and half of all tasks in one project: too slow in that project. The usual times were about 100 ms on the list, 150 ms on the list with done tasks, and 165 ms on the board.
  - Search: results showed about 150 ms after a key. This includes the wait of 120 ms for the next key.
