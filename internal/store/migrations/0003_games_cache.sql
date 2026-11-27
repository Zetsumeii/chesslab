-- Best known engine result per position, engine and result-affecting
-- settings. lines is a JSON array of analysis lines (White's point of view).
CREATE TABLE analysis_cache (
    position_key  TEXT NOT NULL,    -- first 4 FEN fields
    engine_id     TEXT NOT NULL,
    settings_hash TEXT NOT NULL,
    depth         INTEGER NOT NULL,
    nodes         INTEGER NOT NULL,
    time_ms       INTEGER NOT NULL,
    lines         TEXT NOT NULL,
    updated_at    INTEGER NOT NULL, -- unix seconds
    PRIMARY KEY (position_key, engine_id, settings_hash)
) STRICT, WITHOUT ROWID;

-- Imported or analyzed games. Metadata comes from the PGN headers (parsed
-- by the frontend). analysis is the JSON result of a full-game analysis.
CREATE TABLE games (
    id         INTEGER PRIMARY KEY,
    source     TEXT NOT NULL CHECK (source IN ('pgn', 'lichess', 'chesscom')),
    source_id  TEXT NOT NULL,  -- site game id, or a hash of the PGN
    pgn        TEXT NOT NULL,
    white      TEXT NOT NULL DEFAULT '',
    black      TEXT NOT NULL DEFAULT '',
    white_elo  INTEGER,
    black_elo  INTEGER,
    result     TEXT NOT NULL DEFAULT '*',
    date       TEXT NOT NULL DEFAULT '',
    event      TEXT NOT NULL DEFAULT '',
    url        TEXT NOT NULL DEFAULT '',
    analysis   TEXT,
    created_at INTEGER NOT NULL,
    UNIQUE (source, source_id)
) STRICT;

CREATE INDEX games_created_at ON games (created_at DESC);
