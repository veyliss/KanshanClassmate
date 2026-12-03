ALTER TABLE learning_goals ADD COLUMN pending_milestones TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(pending_milestones));
ALTER TABLE path_adjustments ADD COLUMN mode TEXT NOT NULL DEFAULT 'adjust' CHECK (mode IN ('adjust','extend'));
