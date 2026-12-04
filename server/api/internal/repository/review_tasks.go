package repository

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"strings"
)

type ReviewTask struct {
	ID              string  `json:"id"`
	GoalID          string  `json:"goal_id"`
	GoalTitle       string  `json:"goal_title"`
	StepID          string  `json:"step_id"`
	StepTitle       string  `json:"step_title"`
	Focus           string  `json:"focus"`
	Status          string  `json:"status"`
	Revision        int     `json:"revision"`
	ReviewedAt      *string `json:"reviewed_at"`
	ResultMessageID string  `json:"result_message_id,omitempty"`
}

var ErrReviewConflict = errors.New("review task has changed")

const reviewTaskSelect = `SELECT m.id,g.id,g.input,s.id,s.title,m.content,r.status,r.revision,
	strftime('%Y-%m-%dT%H:%M:%SZ',r.reviewed_at),COALESCE(result.feedback_id,'')
	FROM review_tasks r JOIN memories m ON m.id=r.memory_id AND m.kind='learning'
	JOIN learning_steps s ON s.id=r.step_id
	JOIN learning_goals g ON g.id=s.goal_id AND g.user_id=m.user_id
	LEFT JOIN learning_results result ON result.review_id=r.memory_id
	WHERE m.user_id=?`

type reviewTaskReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func scanReviewTask(row interface{ Scan(...any) error }) (ReviewTask, error) {
	var task ReviewTask
	var reviewedAt sql.NullString
	err := row.Scan(&task.ID, &task.GoalID, &task.GoalTitle, &task.StepID, &task.StepTitle,
		&task.Focus, &task.Status, &task.Revision, &reviewedAt, &task.ResultMessageID)
	if err != nil {
		return task, err
	}
	task.Focus = strings.TrimSpace(strings.TrimPrefix(task.Focus, "复习「"+task.StepTitle+"」："))
	if reviewedAt.Valid {
		task.ReviewedAt = &reviewedAt.String
	}
	return task, nil
}

func ListReviewTasks(ctx context.Context, db *sql.DB, userID string) ([]ReviewTask, error) {
	rows, err := db.QueryContext(ctx, reviewTaskSelect+" ORDER BY (r.status='mastered'),m.updated_at DESC,m.rowid DESC", userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tasks := []ReviewTask{}
	for rows.Next() {
		task, err := scanReviewTask(rows)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, task)
	}
	return tasks, rows.Err()
}

func readReviewTask(ctx context.Context, reader reviewTaskReader, userID, id string) (ReviewTask, error) {
	return scanReviewTask(reader.QueryRowContext(ctx, reviewTaskSelect+" AND r.memory_id=?", userID, id))
}

func ReadReviewTask(ctx context.Context, db *sql.DB, userID, id string) (ReviewTask, error) {
	return readReviewTask(ctx, db, userID, id)
}

func SetReviewResult(ctx context.Context, db *sql.DB, userID, id, status string, expectedRevision int) (ReviewTask, error) {
	var task ReviewTask
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return task, err
	}
	defer tx.Rollback()
	task, err = readReviewTask(ctx, tx, userID, id)
	if err != nil {
		return task, err
	}
	if status != "needs_practice" && status != "mastered" {
		return task, errors.New("invalid review result")
	}
	if expectedRevision < 1 || (expectedRevision != task.Revision &&
		!(expectedRevision == task.Revision-1 && status == task.Status)) {
		return task, ErrReviewConflict
	}
	if status == task.Status {
		return task, tx.Commit()
	}
	result, err := tx.ExecContext(ctx, `UPDATE review_tasks SET status=?,revision=revision+1,reviewed_at=CURRENT_TIMESTAMP
		WHERE memory_id=? AND revision=? AND EXISTS (
		SELECT 1 FROM memories m JOIN learning_steps s ON s.id=review_tasks.step_id
		JOIN learning_goals g ON g.id=s.goal_id AND g.user_id=m.user_id
		WHERE m.id=review_tasks.memory_id AND m.user_id=? AND m.kind='learning')`, status, id, expectedRevision, userID)
	if err != nil {
		return task, err
	}
	if changed, err := result.RowsAffected(); err != nil {
		return task, err
	} else if changed != 1 {
		return task, ErrReviewConflict
	}
	task, err = readReviewTask(ctx, tx, userID, id)
	if err != nil {
		return task, err
	}
	return task, tx.Commit()
}

func saveLearningReviewMemory(ctx context.Context, tx *sql.Tx, userID, messageID, content string) error {
	var stepID string
	err := tx.QueryRowContext(ctx, `SELECT s.id FROM messages m
		JOIN conversations c ON c.id=m.conversation_id AND c.user_id=?
		JOIN learning_goals g ON g.id=c.goal_id AND g.user_id=c.user_id
		JOIN learning_steps s ON s.id=m.step_id AND s.goal_id=g.id
		JOIN users u ON u.id=c.user_id
		WHERE m.id=? AND m.role='assistant' AND m.status='completed' AND m.sequence>u.context_after_sequence`, userID, messageID).Scan(&stepID)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && strings.TrimSpace(content) == "") {
		return nil
	}
	if err != nil {
		return err
	}
	var memoryID string
	err = tx.QueryRowContext(ctx, `INSERT INTO memories(id,user_id,kind,key,content) VALUES(?,?,'learning',?,?)
		ON CONFLICT(user_id,kind,key) DO UPDATE SET content=excluded.content,updated_at=CURRENT_TIMESTAMP
		RETURNING id`, rand.Text(), userID, "review-step:"+stepID, content).Scan(&memoryID)
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO review_tasks(memory_id,step_id) VALUES(?,?)
		ON CONFLICT(memory_id) DO UPDATE SET status='pending',revision=review_tasks.revision+1,reviewed_at=NULL
		WHERE review_tasks.step_id=excluded.step_id`, memoryID, stepID)
	if err != nil {
		return err
	}
	if changed, err := result.RowsAffected(); err != nil {
		return err
	} else if changed != 1 {
		return errors.New("review task stage mismatch")
	}
	return nil
}
