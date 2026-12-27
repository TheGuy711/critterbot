-- Times are Unix milliseconds.
CREATE TABLE IF NOT EXISTS players (
    guild_id     TEXT NOT NULL,
    user_id      TEXT NOT NULL,
    last_explore INTEGER NOT NULL,
    PRIMARY KEY (guild_id, user_id)
);

CREATE TABLE IF NOT EXISTS encounters (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    guild_id   TEXT NOT NULL,
    species    TEXT NOT NULL,
    level      INTEGER NOT NULL,
    expires_at INTEGER NOT NULL,
    caught_by  TEXT
);

CREATE TABLE IF NOT EXISTS attempts (
    encounter_id INTEGER NOT NULL REFERENCES encounters (id),
    user_id      TEXT NOT NULL,
    used         INTEGER NOT NULL,
    PRIMARY KEY (encounter_id, user_id)
);

CREATE TABLE IF NOT EXISTS creatures (
    id        INTEGER PRIMARY KEY AUTOINCREMENT,
    guild_id  TEXT NOT NULL,
    user_id   TEXT NOT NULL,
    species   TEXT NOT NULL,
    level     INTEGER NOT NULL,
    caught_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS creatures_owner_idx ON creatures (guild_id, user_id);
