package repository

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

type LearningResult struct {
	QuestionID string  `json:"question_id"`
	FeedbackID string  `json:"feedback_id"`
	Status     string  `json:"status"`
	Revision   int     `json:"revision"`
	ReviewID   *string `json:"review_id"`
	Evidence   string  `json:"evidence"`
	Feedback   string  `json:"feedback"`
}

type LearningResultDraft struct {
	Kind     string          `json:"kind"`
	Material NoteExcerpt     `json:"material"`
	Question string          `json:"question"`
	Evidence string          `json:"evidence"`
	Feedback string          `json:"feedback"`
	Current  *LearningResult `json:"current"`
}

type learningResultTarget struct {
	StepID, QuestionID, Kind, Question string
	Material                           NoteExcerpt
}

func (t learningResultTarget) key() string {
	if t.Kind == "conclusion" {
		return t.Material.ID
	}
	return t.QuestionID
}

var ErrLearningResultConflict = errors.New("learning result has changed")
var ErrEvidenceTarget = errors.New("learning evidence target is unavailable")

func readLearningResultTarget(ctx context.Context, tx *sql.Tx, conversationID, stepID, questionID string) (learningResultTarget, error) {
	target := learningResultTarget{QuestionID: questionID}
	var snapshot string
	err := tx.QueryRowContext(ctx, `SELECT q.step_id,q.content,CASE WHEN a.excerpt_context IS NOT NULL THEN 'quiz' ELSE 'conclusion' END,
		COALESCE(a.excerpt_context,a.conclusion_context)
		FROM messages q JOIN messages a ON a.conversation_id=q.conversation_id AND a.request_id=q.request_id AND a.role='user'
		WHERE q.conversation_id=? AND q.id=? AND q.step_id=? AND q.role='assistant' AND q.status='completed'
		AND (a.excerpt_context IS NOT NULL OR json_extract(a.conclusion_context,'$.conclusion.status')='pending')`,
		conversationID, questionID, stepID).Scan(&target.StepID, &target.Question, &target.Kind, &snapshot)
	if errors.Is(err, sql.ErrNoRows) {
		return target, ErrEvidenceTarget
	}
	if err != nil {
		return target, err
	}
	if err := json.Unmarshal([]byte(snapshot), &target.Material); err != nil {
		return target, err
	}
	if target.Kind == "conclusion" {
		var id string
		err = tx.QueryRowContext(ctx, "SELECT id FROM learning_note_excerpts WHERE id=? AND step_id=?", target.Material.ID, stepID).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return target, ErrEvidenceTarget
		}
	}
	return target, err
}

func learningResultDraft(ctx context.Context, tx *sql.Tx, userID, conversationID, feedbackID string) (LearningResultDraft, learningResultTarget, error) {
	var draft LearningResultDraft
	var stepID, questionID string
	err := tx.QueryRowContext(ctx, `SELECT f.step_id,a.evidence_for_id,a.content,f.content
		FROM messages f JOIN conversations c ON c.id=f.conversation_id AND c.user_id=?
		JOIN messages a ON a.conversation_id=f.conversation_id AND a.request_id=f.request_id AND a.role='user'
		WHERE f.id=? AND f.conversation_id=? AND f.role='assistant' AND f.status='completed' AND a.evidence_for_id IS NOT NULL`,
		userID, feedbackID, conversationID).Scan(&stepID, &questionID, &draft.Evidence, &draft.Feedback)
	if err != nil {
		return draft, learningResultTarget{}, err
	}
	target, err := readLearningResultTarget(ctx, tx, conversationID, stepID, questionID)
	if err != nil {
		return draft, target, err
	}
	draft.Kind, draft.Material, draft.Question = target.Kind, target.Material, target.Question
	draft.Current, err = readLearningResult(ctx, tx, target.key())
	return draft, target, err
}

func readLearningResult(ctx context.Context, tx *sql.Tx, key string) (*LearningResult, error) {
	var data string
	err := tx.QueryRowContext(ctx, "SELECT summary FROM learning_result_details WHERE target_id=?", key).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var result LearningResult
	return &result, json.Unmarshal([]byte(data), &result)
}

func ReadLearningResultDraft(ctx context.Context, db *sql.DB, userID, conversationID, feedbackID string) (LearningResultDraft, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return LearningResultDraft{}, err
	}
	defer tx.Rollback()
	draft, _, err := learningResultDraft(ctx, tx, userID, conversationID, feedbackID)
	return draft, err
}

func SaveLearningResult(ctx context.Context, db *sql.DB, userID, conversationID, feedbackID, status string, revision int) (*LearningResult, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	draft, target, err := learningResultDraft(ctx, tx, userID, conversationID, feedbackID)
	if err != nil {
		return nil, err
	}
	var previous int
	var reviewID *string
	if current := draft.Current; current != nil {
		previous, reviewID = current.Revision, current.ReviewID
		syncReview := (status == "resolved" && reviewID != nil) || (status == "needs_practice" && reviewID == nil)
		// Only a confirmation of the current revision can update a task after self-assessment.
		if current.FeedbackID == feedbackID && current.Status == status && (revision != previous || !syncReview) {
			return current, nil
		}
	}
	if revision != previous {
		return nil, ErrLearningResultConflict
	}
	if status == "needs_practice" {
		id, err := saveResultPractice(ctx, tx, userID, target, draft.Feedback)
		if err != nil {
			return nil, err
		}
		reviewID = &id
	} else if reviewID != nil {
		if _, err := tx.ExecContext(ctx, `UPDATE review_tasks SET status='mastered',revision=revision+1,reviewed_at=CURRENT_TIMESTAMP
			WHERE memory_id=? AND status<>'mastered'`, *reviewID); err != nil {
			return nil, err
		}
	}
	var conclusionID, excerptID string
	if target.Kind == "conclusion" {
		conclusionID = target.Material.ID
	} else {
		excerptID = target.Material.ID
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO learning_results(target_id,conclusion_id,excerpt_id,question_id,feedback_id,status,revision,review_id)
		VALUES(?,NULLIF(?,''),NULLIF(?,''),?,?,?,?,?)
		ON CONFLICT(target_id) DO UPDATE SET question_id=excluded.question_id,feedback_id=excluded.feedback_id,
		status=excluded.status,revision=excluded.revision,review_id=excluded.review_id`,
		target.key(), conclusionID, excerptID, target.QuestionID, feedbackID, status, previous+1, reviewID)
	if err != nil {
		return nil, err
	}
	result, err := readLearningResult(ctx, tx, target.key())
	if err != nil {
		return nil, err
	}
	return result, tx.Commit()
}

func saveResultPractice(ctx context.Context, tx *sql.Tx, userID string, target learningResultTarget, feedback string) (string, error) {
	focus := "复习自测 · " + trimRunes(strings.TrimSpace(target.Question), 320)
	if target.Kind == "conclusion" {
		focus = "验证结论 · " + trimRunes(target.Material.Text, 320)
	}
	focus += "\n看山反馈 · " + trimRunes(strings.TrimSpace(feedback), 280)
	var id string
	err := tx.QueryRowContext(ctx, `INSERT INTO memories(id,user_id,kind,key,content) VALUES(?,?,'learning',?,?)
		ON CONFLICT(user_id,kind,key) DO UPDATE SET content=excluded.content,updated_at=CURRENT_TIMESTAMP RETURNING id`,
		rand.Text(), userID, "learning-result:"+target.key(), focus).Scan(&id)
	if err != nil {
		return "", err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO review_tasks(memory_id,step_id,status,reviewed_at) VALUES(?,?,'needs_practice',CURRENT_TIMESTAMP)
		ON CONFLICT(memory_id) DO UPDATE SET status='needs_practice',revision=revision+1,reviewed_at=CURRENT_TIMESTAMP`, id, target.StepID)
	return id, err
}
