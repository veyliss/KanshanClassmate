ALTER TABLE learning_goals ADD COLUMN path_version INTEGER NOT NULL DEFAULT 1 CHECK (path_version >= 1);

-- Foreign keys are disabled only on the migration's dedicated connection.
-- Keep the original stage IDs so all messages, citations and results survive.
CREATE TABLE learning_steps_new (
    id           TEXT PRIMARY KEY NOT NULL,
    goal_id      TEXT NOT NULL REFERENCES learning_goals(id) ON DELETE CASCADE,
    position     INTEGER NOT NULL CHECK (position BETWEEN 1 AND 5),
    title        TEXT NOT NULL,
    description  TEXT NOT NULL,
    UNIQUE (goal_id, id)
) STRICT;
INSERT INTO learning_steps_new SELECT id, goal_id, position, title, description FROM learning_steps;
DROP TABLE learning_steps;
ALTER TABLE learning_steps_new RENAME TO learning_steps;

CREATE TABLE path_versions (
    goal_id    TEXT NOT NULL REFERENCES learning_goals(id) ON DELETE CASCADE,
    version    INTEGER NOT NULL CHECK (version >= 1),
    reason     TEXT NOT NULL,
    feedback   TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (goal_id, version)
) STRICT;

CREATE TABLE path_version_steps (
    goal_id  TEXT NOT NULL,
    version  INTEGER NOT NULL,
    step_id  TEXT NOT NULL,
    position INTEGER NOT NULL CHECK (position BETWEEN 1 AND 5),
    PRIMARY KEY (goal_id, version, step_id),
    UNIQUE (goal_id, version, position),
    FOREIGN KEY (goal_id, version) REFERENCES path_versions(goal_id, version) ON DELETE CASCADE,
    FOREIGN KEY (goal_id, step_id) REFERENCES learning_steps(goal_id, id) ON DELETE CASCADE
) STRICT;

INSERT INTO path_versions(goal_id, version, reason, feedback, created_at)
SELECT id, 1, '初始学习路径', '', created_at FROM learning_goals;
INSERT INTO path_version_steps(goal_id, version, step_id, position)
SELECT goal_id, 1, id, position FROM learning_steps;

-- Preserve direct SQL fixtures and the normal initial-goal insertion path.
CREATE TRIGGER initial_path_version AFTER INSERT ON learning_goals BEGIN
    INSERT INTO path_versions(goal_id, version, reason, feedback, created_at)
    VALUES(NEW.id, NEW.path_version, '初始学习路径', '', NEW.created_at);
END;
CREATE TRIGGER add_current_path_step AFTER INSERT ON learning_steps BEGIN
    INSERT INTO path_version_steps(goal_id, version, step_id, position)
    SELECT NEW.goal_id, path_version, NEW.id, NEW.position FROM learning_goals WHERE id=NEW.goal_id;
END;

CREATE TABLE path_adjustments (
    id                TEXT PRIMARY KEY NOT NULL,
    goal_id           TEXT NOT NULL REFERENCES learning_goals(id) ON DELETE CASCADE,
    base_version      INTEGER NOT NULL,
    feedback          TEXT NOT NULL,
    reason            TEXT NOT NULL,
    kept_steps        TEXT NOT NULL CHECK (json_valid(kept_steps)),
    replacement_steps TEXT NOT NULL CHECK (json_valid(replacement_steps)),
    applied_version   INTEGER,
    created_at        TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (goal_id, base_version) REFERENCES path_versions(goal_id, version),
    FOREIGN KEY (goal_id, applied_version) REFERENCES path_versions(goal_id, version)
) STRICT;
