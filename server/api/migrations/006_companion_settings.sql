CREATE TABLE companion_settings (
    user_id           TEXT PRIMARY KEY NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    greetings_enabled INTEGER NOT NULL DEFAULT 1 CHECK (greetings_enabled IN (0, 1)),
    do_not_disturb    INTEGER NOT NULL DEFAULT 0 CHECK (do_not_disturb IN (0, 1)),
    resting           INTEGER NOT NULL DEFAULT 0 CHECK (resting IN (0, 1)),
    last_greeted_at   TEXT
) STRICT;
