ALTER TABLE messages ADD COLUMN evidence_for_id TEXT REFERENCES messages(id) ON DELETE SET NULL;

-- Result-based practice is scoped to an individual conclusion or quiz.
-- Existing automatic review tasks retain their stage-based memory keys.
CREATE TABLE review_tasks_new (
    memory_id   TEXT PRIMARY KEY NOT NULL REFERENCES memories(id) ON DELETE CASCADE,
    step_id     TEXT NOT NULL REFERENCES learning_steps(id) ON DELETE CASCADE,
    status      TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'needs_practice', 'mastered')),
    revision    INTEGER NOT NULL DEFAULT 1 CHECK (revision >= 1),
    reviewed_at TEXT,
    CHECK ((status = 'pending' AND reviewed_at IS NULL) OR (status <> 'pending' AND reviewed_at IS NOT NULL))
) STRICT;
INSERT INTO review_tasks_new SELECT memory_id, step_id, status, revision, reviewed_at FROM review_tasks;
DROP TABLE review_tasks;
ALTER TABLE review_tasks_new RENAME TO review_tasks;
CREATE INDEX review_tasks_step ON review_tasks(step_id);

CREATE TABLE learning_results (
    target_id     TEXT PRIMARY KEY NOT NULL,
    conclusion_id TEXT UNIQUE REFERENCES learning_note_excerpts(id) ON DELETE CASCADE,
    excerpt_id    TEXT,
    question_id   TEXT NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
    feedback_id   TEXT NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
    status        TEXT NOT NULL CHECK (status IN ('resolved', 'needs_practice')),
    revision      INTEGER NOT NULL CHECK (revision >= 1),
    review_id     TEXT UNIQUE REFERENCES review_tasks(memory_id) ON DELETE SET NULL,
    CHECK ((conclusion_id IS NOT NULL AND excerpt_id IS NULL AND target_id=conclusion_id) OR
        (conclusion_id IS NULL AND excerpt_id IS NOT NULL AND target_id=question_id))
) STRICT;
CREATE INDEX learning_results_excerpt ON learning_results(excerpt_id);
CREATE INDEX learning_results_question ON learning_results(question_id);

CREATE TRIGGER learning_result_delete_practice AFTER DELETE ON learning_results
WHEN OLD.review_id IS NOT NULL
BEGIN
    DELETE FROM memories WHERE id=OLD.review_id;
END;

CREATE VIEW learning_result_details AS
SELECT r.target_id, r.conclusion_id, r.excerpt_id, r.question_id, r.feedback_id, r.status, r.revision, r.review_id,
    q.sequence AS question_sequence,
    json_object('question_id',r.question_id,'feedback_id',r.feedback_id,'status',r.status,'revision',r.revision,
        'review_id',r.review_id,'evidence',substr(a.content,1,360),'feedback',substr(f.content,1,480)) AS summary
FROM learning_results r
JOIN messages q ON q.id=r.question_id
JOIN messages f ON f.id=r.feedback_id
JOIN messages a ON a.conversation_id=f.conversation_id AND a.request_id=f.request_id AND a.role='user';
