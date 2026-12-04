CREATE TABLE learning_notes (
    step_id  TEXT PRIMARY KEY NOT NULL REFERENCES learning_steps(id) ON DELETE CASCADE,
    content  TEXT NOT NULL DEFAULT '' CHECK (length(content) <= 24000),
    revision INTEGER NOT NULL DEFAULT 0 CHECK (revision >= 0)
) STRICT;

CREATE TABLE learning_note_excerpts (
    id        TEXT PRIMARY KEY NOT NULL,
    step_id   TEXT NOT NULL REFERENCES learning_notes(step_id) ON DELETE CASCADE,
    dedup_key TEXT NOT NULL,
    snapshot  TEXT NOT NULL CHECK (json_valid(snapshot)),
    UNIQUE (step_id, dedup_key)
) STRICT;
