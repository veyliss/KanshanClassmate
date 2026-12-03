ALTER TABLE learning_steps ADD COLUMN branch_parent_id TEXT REFERENCES learning_steps(id) ON DELETE CASCADE;
ALTER TABLE learning_steps ADD COLUMN branch_source_id TEXT REFERENCES messages(id) ON DELETE SET NULL;
ALTER TABLE learning_steps ADD COLUMN branch_request_id TEXT;

CREATE INDEX learning_branches_by_parent ON learning_steps(branch_parent_id) WHERE branch_parent_id IS NOT NULL;
CREATE UNIQUE INDEX learning_branch_request ON learning_steps(goal_id, branch_request_id) WHERE branch_request_id IS NOT NULL;
CREATE UNIQUE INDEX learning_branch_source ON learning_steps(branch_parent_id, branch_source_id) WHERE branch_source_id IS NOT NULL;

DROP TRIGGER add_current_path_step;
CREATE TRIGGER add_current_path_step AFTER INSERT ON learning_steps WHEN NEW.branch_parent_id IS NULL BEGIN
    INSERT INTO path_version_steps(goal_id, version, step_id, position)
    SELECT NEW.goal_id, path_version, NEW.id, NEW.position FROM learning_goals WHERE id=NEW.goal_id;
END;
