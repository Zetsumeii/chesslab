CREATE TABLE repertoires (
    id         INTEGER PRIMARY KEY,
    name       TEXT NOT NULL,
    color      TEXT NOT NULL CHECK (color IN ('white', 'black')),
    created_at INTEGER NOT NULL
) STRICT;

-- A repertoire is a graph of positions (keys = first 4 FEN fields), so
-- transpositions are shared. Moves where the repertoire's side is to move
-- are "user" moves; one of them per position is the main one.
CREATE TABLE repertoire_moves (
    repertoire_id INTEGER NOT NULL REFERENCES repertoires (id) ON DELETE CASCADE,
    from_key      TEXT NOT NULL,
    uci           TEXT NOT NULL,
    san           TEXT NOT NULL,
    to_key        TEXT NOT NULL,
    is_user_move  INTEGER NOT NULL CHECK (is_user_move IN (0, 1)),
    is_main       INTEGER NOT NULL DEFAULT 0 CHECK (is_main IN (0, 1)),
    comment       TEXT NOT NULL DEFAULT '',
    created_at    INTEGER NOT NULL,
    PRIMARY KEY (repertoire_id, from_key, uci)
) STRICT, WITHOUT ROWID;

CREATE INDEX repertoire_moves_to ON repertoire_moves (repertoire_id, to_key);
