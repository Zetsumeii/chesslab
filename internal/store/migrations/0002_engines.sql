-- Engine settings. Engines are declared in config.toml, which provides the
-- defaults; a row holds the user's current settings for one engine.
CREATE TABLE engines (
    id            TEXT PRIMARY KEY,
    name          TEXT NOT NULL,
    path          TEXT NOT NULL,
    enabled       INTEGER NOT NULL CHECK (enabled IN (0, 1)),
    arrow_color   TEXT NOT NULL,
    limit_type    TEXT NOT NULL CHECK (limit_type IN ('depth', 'movetime', 'nodes', 'infinite')),
    limit_value   INTEGER NOT NULL,
    multipv       INTEGER NOT NULL,
    threads       INTEGER NOT NULL,
    hash_mb       INTEGER NOT NULL,
    extra_options TEXT NOT NULL DEFAULT '{}' -- JSON object of UCI option name → value
) STRICT;
