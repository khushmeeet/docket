-- 0001: the version 1 schema from the product spec, plus indexes for the main lists.

CREATE TYPE task_type   AS ENUM ('feature', 'enhancement', 'bugfix');
CREATE TYPE task_status AS ENUM ('inbox', 'todo', 'doing', 'done');

CREATE TABLE projects (
  id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  key         text NOT NULL UNIQUE CHECK (key ~ '^[A-Z][A-Z0-9]{1,3}$'),
  name        text NOT NULL,
  color       text NOT NULL,
  next_seq    integer NOT NULL DEFAULT 1,
  archived_at timestamptz
);

CREATE TABLE tasks (
  id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  project_id  bigint NOT NULL REFERENCES projects (id),
  seq         integer NOT NULL,
  title       text NOT NULL,
  type        task_type NOT NULL DEFAULT 'feature',
  body        text NOT NULL DEFAULT '',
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
CREATE INDEX tasks_status_idx ON tasks (status, project_id) WHERE archived_at IS NULL;

CREATE TABLE checklist_items (
  id       bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  task_id  bigint NOT NULL REFERENCES tasks (id) ON DELETE CASCADE,
  position integer NOT NULL,
  text     text NOT NULL,
  done     boolean NOT NULL DEFAULT false
);
CREATE INDEX checklist_items_task_idx ON checklist_items (task_id, position);

CREATE TABLE notes (
  project_id bigint PRIMARY KEY REFERENCES projects (id),
  body       text NOT NULL DEFAULT '',
  updated_at timestamptz NOT NULL DEFAULT now()
);
