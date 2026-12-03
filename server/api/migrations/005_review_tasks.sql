CREATE TABLE review_tasks (
    memory_id   TEXT PRIMARY KEY NOT NULL REFERENCES memories(id) ON DELETE CASCADE,
    step_id     TEXT NOT NULL UNIQUE REFERENCES learning_steps(id) ON DELETE CASCADE,
    status      TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'needs_practice', 'mastered')),
    revision    INTEGER NOT NULL DEFAULT 1 CHECK (revision >= 1),
    reviewed_at TEXT,
    CHECK ((status = 'pending' AND reviewed_at IS NULL) OR (status <> 'pending' AND reviewed_at IS NOT NULL))
) STRICT;

-- Old text only identifies a stage by title. Bind it only when both its format
-- and the learner's complete set of stage titles identify exactly one stage.
WITH candidates AS (
    SELECT m.id AS memory_id, m.user_id, MIN(s.id) AS step_id
    FROM memories m
    JOIN learning_goals g ON g.user_id = m.user_id
    JOIN learning_steps s ON s.goal_id = g.id AND m.key = 'review:' || s.title
    WHERE m.kind = 'learning' AND s.title <> ''
      AND substr(m.content, 1, length('复习「' || s.title || '」：')) = '复习「' || s.title || '」：'
      AND length(trim(substr(m.content, length('复习「' || s.title || '」：') + 1))) > 0
    GROUP BY m.id, m.user_id
    HAVING COUNT(*) = 1
)
INSERT INTO review_tasks(memory_id, step_id)
SELECT candidate.memory_id, candidate.step_id FROM candidates candidate
WHERE NOT EXISTS (
    SELECT 1 FROM memories stable
    WHERE stable.user_id = candidate.user_id AND stable.kind = 'learning'
      AND stable.key = 'review-step:' || candidate.step_id
);

UPDATE memories SET key = 'review-step:' || (SELECT step_id FROM review_tasks WHERE memory_id = memories.id)
WHERE id IN (SELECT memory_id FROM review_tasks);
