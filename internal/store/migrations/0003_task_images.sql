-- The images of a task. They are in the database, so that a pg_dump backup has all the
-- data, and Docket needs no disk of its own.
CREATE TABLE task_images (
  id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  task_id    bigint NOT NULL REFERENCES tasks (id) ON DELETE CASCADE,
  name       text NOT NULL,
  type       text NOT NULL CHECK (type IN ('image/png', 'image/jpeg', 'image/gif', 'image/webp')),
  size       integer NOT NULL,
  data       bytea NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
-- Image files are already compressed, so PostgreSQL does not try it again.
ALTER TABLE task_images ALTER COLUMN data SET STORAGE EXTERNAL;
CREATE INDEX task_images_task_idx ON task_images (task_id, id);
