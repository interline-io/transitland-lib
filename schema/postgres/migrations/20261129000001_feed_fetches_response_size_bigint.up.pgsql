-- A static archive can pass 2 GiB, which overflows an integer. Widening the column
-- rewrites every partition of feed_fetches under an exclusive lock, which blocks
-- fetch inserts until the rewrite finishes.
BEGIN;

ALTER TABLE feed_fetches ALTER COLUMN response_size TYPE bigint;

COMMIT;
