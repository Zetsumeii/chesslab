-- Review statistics per repertoire position (where the user is to move).
-- The spaced repetition columns are not used yet: a future scheduler
-- (SM-2 or FSRS) fills them without needing a table rewrite.
CREATE TABLE review_stats (
    repertoire_id    INTEGER NOT NULL REFERENCES repertoires (id) ON DELETE CASCADE,
    position_key     TEXT NOT NULL,
    attempts         INTEGER NOT NULL DEFAULT 0,
    failures         INTEGER NOT NULL DEFAULT 0,
    last_reviewed_at INTEGER,          -- unix seconds
    last_correct     INTEGER,          -- 1 or 0: result of the last review
    streak           INTEGER NOT NULL DEFAULT 0, -- consecutive correct reviews
    -- spaced repetition (NULL until a scheduler exists)
    due_at           INTEGER,          -- unix seconds
    interval_days    REAL,             -- SM-2
    ease             REAL,             -- SM-2
    stability        REAL,             -- FSRS
    difficulty       REAL,             -- FSRS
    PRIMARY KEY (repertoire_id, position_key)
) STRICT, WITHOUT ROWID;

-- Every review answer, for history and to tune a future scheduler.
CREATE TABLE review_log (
    id            INTEGER PRIMARY KEY,
    repertoire_id INTEGER NOT NULL REFERENCES repertoires (id) ON DELETE CASCADE,
    position_key  TEXT NOT NULL,
    reviewed_at   INTEGER NOT NULL,    -- unix seconds
    correct       INTEGER NOT NULL CHECK (correct IN (0, 1)),
    played_uci    TEXT NOT NULL DEFAULT ''
) STRICT;

CREATE INDEX review_log_position ON review_log (repertoire_id, position_key, reviewed_at);
