CREATE TABLE users (
    id                 TEXT PRIMARY KEY NOT NULL,
    session_token_hash BLOB NOT NULL UNIQUE CHECK (length(session_token_hash) = 32),
    created_at         TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
) STRICT;

CREATE TABLE learning_goals (
    id                TEXT PRIMARY KEY NOT NULL,
    user_id           TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    client_request_id TEXT NOT NULL,
    input             TEXT NOT NULL CHECK (length(trim(input)) > 0),
    status            TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'archived')),
    created_at        TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (user_id, client_request_id),
    UNIQUE (user_id, id)
) STRICT;

CREATE TABLE learning_steps (
    id           TEXT PRIMARY KEY NOT NULL,
    goal_id      TEXT NOT NULL REFERENCES learning_goals(id) ON DELETE CASCADE,
    position     INTEGER NOT NULL CHECK (position BETWEEN 1 AND 5),
    title        TEXT NOT NULL,
    description  TEXT NOT NULL,
    UNIQUE (goal_id, position)
) STRICT;

CREATE TABLE conversations (
    id         TEXT PRIMARY KEY NOT NULL,
    user_id    TEXT NOT NULL,
    goal_id    TEXT NOT NULL UNIQUE,
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (user_id, goal_id) REFERENCES learning_goals(user_id, id) ON DELETE CASCADE
) STRICT;

CREATE TABLE messages (
    sequence        INTEGER PRIMARY KEY,
    id              TEXT NOT NULL UNIQUE,
    conversation_id TEXT NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    request_id      TEXT NOT NULL,
    role            TEXT NOT NULL CHECK (role IN ('user', 'assistant')),
    content         TEXT NOT NULL DEFAULT '',
    status          TEXT NOT NULL CHECK (status IN ('streaming', 'completed', 'failed')),
    companion_state TEXT CHECK (companion_state IN (
        'idle', 'happy', 'thinking', 'encouraging', 'sleepy', 'curious'
    )),
    created_at      TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CHECK (role = 'assistant' OR (status = 'completed' AND companion_state IS NULL)),
    UNIQUE (conversation_id, request_id, role)
) STRICT;

CREATE INDEX messages_by_conversation ON messages (conversation_id, sequence);
CREATE UNIQUE INDEX one_streaming_reply ON messages (conversation_id) WHERE status = 'streaming';

CREATE TABLE source_refs (
    id         TEXT PRIMARY KEY NOT NULL,
    message_id TEXT NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
    title      TEXT NOT NULL,
    excerpt    TEXT NOT NULL,
    url        TEXT NOT NULL,
    UNIQUE (message_id, url)
) STRICT;

CREATE TABLE memories (
    id         TEXT PRIMARY KEY NOT NULL,
    user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind       TEXT NOT NULL CHECK (kind IN ('preference', 'learning')),
    key        TEXT NOT NULL,
    content    TEXT NOT NULL,
    updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (user_id, kind, key)
) STRICT;

-- A completed step and its XP share one row. Totals are derived from these rows.
CREATE TABLE learning_records (
    step_id      TEXT PRIMARY KEY NOT NULL REFERENCES learning_steps(id) ON DELETE CASCADE,
    xp_awarded   INTEGER NOT NULL CHECK (xp_awarded >= 0),
    completed_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
) STRICT;
