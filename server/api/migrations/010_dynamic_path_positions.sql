-- Rebuild both stage tables without changing IDs or historical memberships.
-- Apply disables foreign keys on the dedicated connection during the rebuild.
DROP TRIGGER add_current_path_step;

CREATE TABLE learning_steps_new (
    id           TEXT PRIMARY KEY NOT NULL,
    goal_id      TEXT NOT NULL REFERENCES learning_goals(id) ON DELETE CASCADE,
    position     INTEGER NOT NULL CHECK (position >= 1),
    title        TEXT NOT NULL,
    description  TEXT NOT NULL,
    UNIQUE (goal_id, id)
) STRICT;
INSERT INTO learning_steps_new(id, goal_id, position, title, description)
SELECT id, goal_id, position, title, description FROM learning_steps;
DROP TABLE learning_steps;
ALTER TABLE learning_steps_new RENAME TO learning_steps;

CREATE TABLE path_version_steps_new (
    goal_id  TEXT NOT NULL,
    version  INTEGER NOT NULL,
    step_id  TEXT NOT NULL,
    position INTEGER NOT NULL CHECK (position >= 1),
    PRIMARY KEY (goal_id, version, step_id),
    UNIQUE (goal_id, version, position),
    FOREIGN KEY (goal_id, version) REFERENCES path_versions(goal_id, version) ON DELETE CASCADE,
    FOREIGN KEY (goal_id, step_id) REFERENCES learning_steps(goal_id, id) ON DELETE CASCADE
) STRICT;
INSERT INTO path_version_steps_new(goal_id, version, step_id, position)
SELECT goal_id, version, step_id, position FROM path_version_steps;
DROP TABLE path_version_steps;
ALTER TABLE path_version_steps_new RENAME TO path_version_steps;

CREATE TRIGGER add_current_path_step AFTER INSERT ON learning_steps BEGIN
    INSERT INTO path_version_steps(goal_id, version, step_id, position)
    SELECT NEW.goal_id, path_version, NEW.id, NEW.position FROM learning_goals WHERE id=NEW.goal_id;
END;
