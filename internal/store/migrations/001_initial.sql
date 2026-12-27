CREATE TABLE users (
    id            INTEGER PRIMARY KEY,
    username      TEXT    NOT NULL UNIQUE,
    password_hash TEXT    NOT NULL,
    created_at    INTEGER NOT NULL
);

CREATE TABLE sessions (
    token_hash TEXT    PRIMARY KEY,
    user_id    INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    expires_at INTEGER NOT NULL
);

CREATE TABLE schedules (
    id                INTEGER PRIMARY KEY,
    container_name    TEXT    NOT NULL,
    action            TEXT    NOT NULL CHECK (action IN ('stop', 'pause')),
    days              INTEGER NOT NULL CHECK (days BETWEEN 1 AND 127),
    start_minute      INTEGER NOT NULL CHECK (start_minute BETWEEN 0 AND 1439),
    end_minute        INTEGER NOT NULL CHECK (end_minute BETWEEN 0 AND 1439),
    enabled           INTEGER NOT NULL DEFAULT 1,
    last_window_start INTEGER,
    opened            INTEGER NOT NULL DEFAULT 0,
    created_at        INTEGER NOT NULL
);

CREATE TABLE actions (
    id             INTEGER PRIMARY KEY,
    container_name TEXT    NOT NULL,
    action         TEXT    NOT NULL,
    origin         TEXT    NOT NULL CHECK (origin IN ('manual', 'schedule')),
    username       TEXT,
    ok             INTEGER NOT NULL,
    detail         TEXT    NOT NULL DEFAULT '',
    created_at     INTEGER NOT NULL
);

CREATE INDEX actions_by_container ON actions (container_name, id DESC);

CREATE TABLE image_defaults (
    image_id TEXT PRIMARY KEY,
    config   BLOB NOT NULL
);
