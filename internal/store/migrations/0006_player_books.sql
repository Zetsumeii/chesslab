-- Opening books built from a player's online games, one per color: what
-- the player (and their opponents) played from each position, with
-- results from the player's point of view. Positions are keyed like
-- repertoires (first four FEN fields), so transpositions merge.
CREATE TABLE player_books (
    id         INTEGER PRIMARY KEY,
    source     TEXT NOT NULL CHECK (source IN ('lichess', 'chesscom')),
    username   TEXT NOT NULL,
    color      TEXT NOT NULL CHECK (color IN ('white', 'black')),
    games      INTEGER NOT NULL,          -- games the book was built from
    max_plies  INTEGER NOT NULL,          -- depth used
    speeds     TEXT NOT NULL DEFAULT '',  -- time controls (comma-separated), '' = all
    created_at INTEGER NOT NULL
) STRICT;

CREATE TABLE player_book_moves (
    book_id  INTEGER NOT NULL REFERENCES player_books (id) ON DELETE CASCADE,
    from_key TEXT NOT NULL,
    uci      TEXT NOT NULL,
    san      TEXT NOT NULL,
    to_key   TEXT NOT NULL,
    games    INTEGER NOT NULL,
    wins     INTEGER NOT NULL,
    draws    INTEGER NOT NULL,
    losses   INTEGER NOT NULL,
    PRIMARY KEY (book_id, from_key, uci)
) STRICT, WITHOUT ROWID;
