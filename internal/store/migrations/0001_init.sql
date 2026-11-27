-- App-wide key/value settings (e.g. eval bar engine, annotation thresholds).
CREATE TABLE settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
) STRICT;
