-- Save files from the creature-catching version also have the tables players,
-- encounters, attempts and creatures. They're left alone and not used.

CREATE TABLE IF NOT EXISTS anglers (
    guild_id    TEXT NOT NULL,
    user_id     TEXT NOT NULL,
    coins       INTEGER NOT NULL CHECK (coins >= 0),
    rod         INTEGER NOT NULL,
    bait_casts  INTEGER NOT NULL,
    reel_casts  INTEGER NOT NULL,
    double_hook INTEGER NOT NULL,
    next_cast   INTEGER NOT NULL, -- Unix milliseconds
    extra       TEXT NOT NULL DEFAULT '{}', -- JSON, see Extra in angler.go
    PRIMARY KEY (guild_id, user_id)
);

-- Fish that haven't been sold yet.
CREATE TABLE IF NOT EXISTS fish (
    id       INTEGER PRIMARY KEY,
    guild_id TEXT NOT NULL,
    user_id  TEXT NOT NULL,
    species  TEXT NOT NULL,
    grams    INTEGER NOT NULL,
    value    INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS fish_owner_idx ON fish (guild_id, user_id);

-- Everything a player ever caught, kept after selling.
CREATE TABLE IF NOT EXISTS fishdex (
    guild_id   TEXT NOT NULL,
    user_id    TEXT NOT NULL,
    species    TEXT NOT NULL,
    caught     INTEGER NOT NULL,
    best_grams INTEGER NOT NULL,
    PRIMARY KEY (guild_id, user_id, species)
);
