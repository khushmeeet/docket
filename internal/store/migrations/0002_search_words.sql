-- Search matches the start of each word as the user types it. The english config alone
-- cannot do that: it drops short common words such as "in" and "to", and it keeps only
-- the stem of a word, so "taili" does not match "tailing" (stem "tail"). The search
-- vector now also holds each word as written, from the simple config.
ALTER TABLE tasks DROP COLUMN search;
ALTER TABLE tasks ADD COLUMN search tsvector GENERATED ALWAYS AS
  (to_tsvector('english', title || ' ' || body) || to_tsvector('simple', title || ' ' || body)) STORED;
CREATE INDEX tasks_search_idx ON tasks USING gin (search);

-- tsquery_and_agg joins queries with AND (&&), one query for each word typed.
CREATE AGGREGATE tsquery_and_agg (tsquery) (SFUNC = tsquery_and, STYPE = tsquery);
