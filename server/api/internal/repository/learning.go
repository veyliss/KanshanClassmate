package repository

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
)

type Step struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Completed   bool   `json:"completed"`
	BranchCount int    `json:"branch_count,omitempty"`
}

type Goal struct {
	ID             string          `json:"id"`
	Title          string          `json:"title"`
	Status         string          `json:"status"`
	ConversationID string          `json:"conversation_id"`
	PathVersion    int             `json:"path_version"`
	Steps          []Step          `json:"steps"`
	Milestones     []PathDraftStep `json:"pending_milestones,omitempty"`
}

type Completion struct {
	GoalID      string `json:"goal_id"`
	StepID      string `json:"step_id"`
	XPAwarded   int    `json:"xp_awarded"`
	CompletedAt string `json:"completed_at"`
}

type Home struct {
	Goals         []Goal       `json:"goals"`
	CurrentGoalID *string      `json:"current_goal_id"`
	CurrentStepID *string      `json:"current_step_id"`
	TotalXP       int          `json:"total_xp"`
	RecentRecords []Completion `json:"recent_records"`
}

type Memory struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Content   string `json:"content"`
	UpdatedAt string `json:"updated_at"`
}

var ErrKeyConflict = errors.New("idempotency key already used for another goal")

func SessionUser(ctx context.Context, db *sql.DB, token string) (string, error) {
	hash := sha256.Sum256([]byte(token))
	var id string
	err := db.QueryRowContext(ctx, `SELECT id FROM users
		WHERE session_token_hash=? AND datetime(created_at, '+30 days') > CURRENT_TIMESTAMP`, hash[:]).Scan(&id)
	return id, err
}

func CreateSession(ctx context.Context, db *sql.DB) (id, token string, err error) {
	id, token = rand.Text(), rand.Text()
	hash := sha256.Sum256([]byte(token))
	_, err = db.ExecContext(ctx, "INSERT INTO users (id, session_token_hash) VALUES (?, ?)", id, hash[:])
	return
}

type goalReader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// Both home and idempotent replays use the same user-scoped ordered projection.
func readGoals(ctx context.Context, reader goalReader, userID string, key string) ([]Goal, error) {
	query := `SELECT g.id, g.input, g.status, c.id, g.path_version,g.pending_milestones,
		s.id,s.title,s.description,r.step_id IS NOT NULL,` + branchCount + `
		FROM learning_goals g JOIN conversations c ON c.goal_id=g.id AND c.user_id=g.user_id
		JOIN path_version_steps p ON p.goal_id=g.id AND p.version=g.path_version
		JOIN learning_steps s ON s.id=p.step_id LEFT JOIN learning_records r ON r.step_id=s.id
		WHERE g.user_id=?`
	args := []any{userID}
	if key != "" {
		query += " AND g.client_request_id=?"
		args = append(args, key)
	}
	rows, err := reader.QueryContext(ctx, query+" ORDER BY g.created_at DESC, g.rowid DESC, p.position", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	goals := []Goal{}
	for rows.Next() {
		var goal Goal
		var step Step
		var milestones string
		if err = rows.Scan(&goal.ID, &goal.Title, &goal.Status, &goal.ConversationID, &goal.PathVersion, &milestones, &step.ID, &step.Title, &step.Description, &step.Completed, &step.BranchCount); err != nil {
			return nil, err
		}
		if len(goals) == 0 || goals[len(goals)-1].ID != goal.ID {
			if err := json.Unmarshal([]byte(milestones), &goal.Milestones); err != nil {
				return nil, err
			}
			goals = append(goals, goal)
		}
		last := &goals[len(goals)-1]
		last.Steps = append(last.Steps, step)
	}
	return goals, rows.Err()
}

func GoalByRequest(ctx context.Context, reader goalReader, userID, key, title string) (*Goal, error) {
	goals, err := readGoals(ctx, reader, userID, key)
	if err != nil || len(goals) == 0 {
		return nil, err
	}
	if goals[0].Title != title {
		return nil, ErrKeyConflict
	}
	return &goals[0], nil
}

func CreateGoal(ctx context.Context, db *sql.DB, userID, key, title string, steps []Step, milestones ...PathDraftStep) (*Goal, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// A second worker may have already committed the plan while the model ran.
	if goal, err := GoalByRequest(ctx, tx, userID, key, title); err != nil || goal != nil {
		return goal, err
	}
	if len(milestones) > 0 {
		milestones, err = normalizedPathDraft(milestones)
		if err != nil {
			return nil, err
		}
	}
	milestonesJSON, err := json.Marshal(append([]PathDraftStep{}, milestones...))
	if err != nil {
		return nil, err
	}
	goal := Goal{ID: rand.Text(), Title: title, Status: "active", ConversationID: rand.Text(), PathVersion: 1, Steps: steps, Milestones: milestones}
	_, err = tx.ExecContext(ctx, "INSERT INTO learning_goals(id,user_id,client_request_id,input,pending_milestones) VALUES (?,?,?,?,?)", goal.ID, userID, key, title, string(milestonesJSON))
	if err != nil {
		return nil, err
	}
	for i := range goal.Steps {
		s := &goal.Steps[i]
		s.ID = rand.Text()
		_, err = tx.ExecContext(ctx, "INSERT INTO learning_steps(id,goal_id,position,title,description) VALUES(?,?,?,?,?)", s.ID, goal.ID, i+1, s.Title, s.Description)
		if err != nil {
			return nil, err
		}
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO conversations(id,user_id,goal_id) VALUES(?,?,?)", goal.ConversationID, userID, goal.ID)
	if err != nil {
		return nil, err
	}
	return &goal, tx.Commit()
}

func ReadHome(ctx context.Context, db *sql.DB, userID string) (Home, error) {
	var home Home
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return home, err
	}
	defer tx.Rollback()
	home.Goals, err = readGoals(ctx, tx, userID, "")
	if err != nil {
		return home, err
	}
	for i := range home.Goals {
		goal := &home.Goals[i]
		if goal.Status == "active" {
			home.CurrentGoalID = &goal.ID
			for j := range goal.Steps {
				if !goal.Steps[j].Completed {
					home.CurrentStepID = &goal.Steps[j].ID
					break
				}
			}
			break
		}
	}
	const records = ` FROM learning_records r JOIN learning_steps s ON s.id=r.step_id
		JOIN learning_goals g ON g.id=s.goal_id WHERE g.user_id=?`
	err = tx.QueryRowContext(ctx, "SELECT COALESCE(SUM(r.xp_awarded),0)"+records, userID).Scan(&home.TotalXP)
	if err != nil {
		return home, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT g.id,r.step_id,r.xp_awarded,strftime('%Y-%m-%dT%H:%M:%SZ',r.completed_at)`+records+
		" ORDER BY r.completed_at DESC, r.rowid DESC LIMIT 20", userID)
	if err != nil {
		return home, err
	}
	defer rows.Close()
	home.RecentRecords = []Completion{}
	for rows.Next() {
		var item Completion
		if err = rows.Scan(&item.GoalID, &item.StepID, &item.XPAwarded, &item.CompletedAt); err != nil {
			return home, err
		}
		home.RecentRecords = append(home.RecentRecords, item)
	}
	if err := rows.Err(); err != nil {
		return home, err
	}
	return home, tx.Commit()
}

func CompleteStep(ctx context.Context, db *sql.DB, userID, goalID, stepID string) (Completion, error) {
	var item Completion
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return item, err
	}
	defer tx.Rollback()
	const ownership = ` FROM learning_steps s JOIN learning_goals g ON g.id=s.goal_id
		WHERE s.id=? AND g.id=? AND g.user_id=?`
	_, err = tx.ExecContext(ctx, "INSERT INTO learning_records(step_id,xp_awarded) SELECT s.id,10"+ownership+
		" AND EXISTS(SELECT 1 FROM path_version_steps p WHERE p.goal_id=g.id AND p.version=g.path_version AND p.step_id=s.id)"+
		" ON CONFLICT(step_id) DO NOTHING", stepID, goalID, userID)
	if err != nil {
		return item, err
	}
	err = tx.QueryRowContext(ctx, `SELECT ?,step_id,xp_awarded,strftime('%Y-%m-%dT%H:%M:%SZ',completed_at)
		FROM learning_records WHERE step_id IN (SELECT s.id`+ownership+")", goalID, stepID, goalID, userID).
		Scan(&item.GoalID, &item.StepID, &item.XPAwarded, &item.CompletedAt)
	if errors.Is(err, sql.ErrNoRows) {
		var owned int
		if ownershipErr := tx.QueryRowContext(ctx, "SELECT 1"+ownership, stepID, goalID, userID).Scan(&owned); ownershipErr != nil {
			return item, ownershipErr
		}
		return item, ErrPathChanged
	}
	if err != nil {
		return item, err
	}
	return item, tx.Commit()
}

func ListMemories(ctx context.Context, db *sql.DB, userID string) ([]Memory, error) {
	rows, err := db.QueryContext(ctx, `SELECT id,kind,content,strftime('%Y-%m-%dT%H:%M:%SZ',updated_at)
		FROM memories WHERE user_id=? ORDER BY updated_at DESC, rowid DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Memory{}
	for rows.Next() {
		var item Memory
		if err = rows.Scan(&item.ID, &item.Kind, &item.Content, &item.UpdatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func DeleteMemory(ctx context.Context, db *sql.DB, userID, id string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, "DELETE FROM memories WHERE user_id=? AND id=?", userID, id)
	if err != nil {
		return err
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if deleted > 0 {
		_, err = tx.ExecContext(ctx, `UPDATE users SET context_after_sequence=MAX(context_after_sequence,
			COALESCE((SELECT MAX(m.sequence) FROM messages m JOIN conversations c ON c.id=m.conversation_id WHERE c.user_id=users.id),0))
			WHERE id=?`, userID)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}
