package repository

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

type PathDraftStep struct {
	Title       string `json:"title"`
	Description string `json:"description"`
}

type PathVersion struct {
	Version   int    `json:"version"`
	Reason    string `json:"reason"`
	Feedback  string `json:"feedback"`
	CreatedAt string `json:"created_at"`
	Steps     []Step `json:"steps"`
}

type PathAdjustment struct {
	ID               string          `json:"id"`
	BaseVersion      int             `json:"base_version"`
	Feedback         string          `json:"feedback"`
	Reason           string          `json:"reason"`
	KeptSteps        []Step          `json:"kept_steps"`
	ReplacementSteps []PathDraftStep `json:"replacement_steps"`
	Mode             string          `json:"mode"`
}

type PathAdjustmentContext struct {
	Goal        Goal         `json:"goal"`
	ReviewTasks []ReviewTask `json:"review_tasks"`
	Extend      bool         `json:"-"`
}

var ErrPathChanged = errors.New("learning path or completed stages have changed")
var ErrPathAdjustmentUnavailable = errors.New("this learning path cannot be adjusted")

func readPathGoal(ctx context.Context, tx *sql.Tx, userID, goalID string) (Goal, error) {
	goal := Goal{Steps: []Step{}}
	var milestones string
	err := tx.QueryRowContext(ctx, `SELECT g.id,g.input,g.status,c.id,g.path_version,g.pending_milestones
		FROM learning_goals g JOIN conversations c ON c.goal_id=g.id AND c.user_id=g.user_id
		WHERE g.id=? AND g.user_id=?`, goalID, userID).
		Scan(&goal.ID, &goal.Title, &goal.Status, &goal.ConversationID, &goal.PathVersion, &milestones)
	if err != nil {
		return goal, err
	}
	if err := json.Unmarshal([]byte(milestones), &goal.Milestones); err != nil {
		return goal, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT s.id,s.title,s.description,r.step_id IS NOT NULL,`+branchCount+`
		FROM path_version_steps p JOIN learning_steps s ON s.id=p.step_id
		LEFT JOIN learning_records r ON r.step_id=s.id
		WHERE p.goal_id=? AND p.version=? ORDER BY p.position`, goalID, goal.PathVersion)
	if err != nil {
		return goal, err
	}
	defer rows.Close()
	for rows.Next() {
		var step Step
		if err := rows.Scan(&step.ID, &step.Title, &step.Description, &step.Completed, &step.BranchCount); err != nil {
			return goal, err
		}
		goal.Steps = append(goal.Steps, step)
	}
	return goal, rows.Err()
}

func pathAdjustable(goal Goal, extend bool) error {
	if goal.Status != "active" {
		return ErrPathAdjustmentUnavailable
	}
	for _, step := range goal.Steps {
		if !step.Completed {
			if extend {
				return ErrPathAdjustmentUnavailable
			}
			return nil
		}
	}
	if extend && len(goal.Milestones) > 0 {
		return nil
	}
	return ErrPathAdjustmentUnavailable
}

func completedPathSteps(steps []Step) []Step {
	completed := []Step{}
	for _, step := range steps {
		if step.Completed {
			completed = append(completed, step)
		}
	}
	return completed
}

func samePathCompletions(first, second []Step) bool {
	ids := func(steps []Step) []string {
		result := []string{}
		for _, step := range steps {
			if step.Completed {
				result = append(result, step.ID)
			}
		}
		sort.Strings(result)
		return result
	}
	return slices.Equal(ids(first), ids(second))
}

func ReadPathAdjustmentContext(ctx context.Context, db *sql.DB, userID, goalID string, expectedVersion int) (PathAdjustmentContext, error) {
	return readPathPlanningContext(ctx, db, userID, goalID, expectedVersion, false)
}

func ReadPathExtensionContext(ctx context.Context, db *sql.DB, userID, goalID string, expectedVersion int) (PathAdjustmentContext, error) {
	return readPathPlanningContext(ctx, db, userID, goalID, expectedVersion, true)
}

func readPathPlanningContext(ctx context.Context, db *sql.DB, userID, goalID string, expectedVersion int, extend bool) (PathAdjustmentContext, error) {
	result := PathAdjustmentContext{ReviewTasks: []ReviewTask{}, Extend: extend}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	result.Goal, err = readPathGoal(ctx, tx, userID, goalID)
	if err != nil {
		return result, err
	}
	if result.Goal.PathVersion != expectedVersion {
		return result, ErrPathChanged
	}
	if err := pathAdjustable(result.Goal, extend); err != nil {
		return result, err
	}
	rows, err := tx.QueryContext(ctx, reviewTaskSelect+` AND g.id=? AND r.status<>'mastered'
		AND EXISTS(SELECT 1 FROM path_version_steps p WHERE p.goal_id=g.id AND p.version=g.path_version AND p.step_id=s.id)
		ORDER BY m.updated_at DESC,m.rowid DESC LIMIT 12`, userID, goalID)
	if err != nil {
		return result, err
	}
	for rows.Next() {
		task, err := scanReviewTask(rows)
		if err != nil {
			rows.Close()
			return result, err
		}
		result.ReviewTasks = append(result.ReviewTasks, task)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return result, err
	}
	if err := rows.Close(); err != nil {
		return result, err
	}
	return result, tx.Commit()
}

func normalizedPathDraft(steps []PathDraftStep) ([]PathDraftStep, error) {
	if len(steps) == 0 {
		return nil, ErrPathAdjustmentUnavailable
	}
	result := make([]PathDraftStep, 0, len(steps))
	for _, step := range steps {
		step.Title, step.Description = strings.TrimSpace(step.Title), strings.TrimSpace(step.Description)
		if step.Title == "" || step.Description == "" || utf8.RuneCountInString(step.Title) > 160 || utf8.RuneCountInString(step.Description) > 1200 {
			return nil, ErrPathAdjustmentUnavailable
		}
		result = append(result, step)
	}
	return result, nil
}

func CreatePathAdjustment(ctx context.Context, db *sql.DB, userID string, basis PathAdjustmentContext, feedback, reason string, replacementSteps []PathDraftStep) (PathAdjustment, error) {
	var adjustment PathAdjustment
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return adjustment, err
	}
	defer tx.Rollback()
	goal, err := readPathGoal(ctx, tx, userID, basis.Goal.ID)
	if err != nil {
		return adjustment, err
	}
	if goal.PathVersion != basis.Goal.PathVersion || !samePathCompletions(goal.Steps, basis.Goal.Steps) {
		return adjustment, ErrPathChanged
	}
	if err := pathAdjustable(goal, basis.Extend); err != nil {
		return adjustment, err
	}
	feedback, reason = strings.TrimSpace(feedback), strings.TrimSpace(reason)
	if (feedback == "" && !basis.Extend) || reason == "" || utf8.RuneCountInString(feedback) > 800 || utf8.RuneCountInString(reason) > 500 {
		return adjustment, ErrPathAdjustmentUnavailable
	}
	kept := completedPathSteps(goal.Steps)
	replacements, err := normalizedPathDraft(replacementSteps)
	if err != nil {
		return adjustment, err
	}
	mode := "adjust"
	if basis.Extend {
		mode = "extend"
	}
	adjustment = PathAdjustment{ID: rand.Text(), BaseVersion: goal.PathVersion, Feedback: feedback, Reason: reason, KeptSteps: kept, ReplacementSteps: replacements, Mode: mode}
	keptJSON, err := json.Marshal(kept)
	if err != nil {
		return adjustment, err
	}
	replacementsJSON, err := json.Marshal(replacements)
	if err != nil {
		return adjustment, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO path_adjustments(id,goal_id,base_version,feedback,reason,kept_steps,replacement_steps,mode)
		VALUES(?,?,?,?,?,?,?,?)`, adjustment.ID, goal.ID, goal.PathVersion, feedback, reason, string(keptJSON), string(replacementsJSON), mode)
	if err != nil {
		return adjustment, err
	}
	return adjustment, tx.Commit()
}

func ConfirmPathAdjustment(ctx context.Context, db *sql.DB, userID, goalID, adjustmentID string) (int, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var baseVersion int
	var feedback, reason, keptJSON, replacementsJSON, mode string
	var applied sql.NullInt64
	err = tx.QueryRowContext(ctx, `SELECT a.base_version,a.feedback,a.reason,a.kept_steps,a.replacement_steps,a.applied_version,a.mode
		FROM path_adjustments a JOIN learning_goals g ON g.id=a.goal_id
		WHERE a.id=? AND a.goal_id=? AND g.user_id=?`, adjustmentID, goalID, userID).
		Scan(&baseVersion, &feedback, &reason, &keptJSON, &replacementsJSON, &applied, &mode)
	if err != nil {
		return 0, err
	}
	if applied.Valid {
		return int(applied.Int64), tx.Commit()
	}
	var keptSnapshot []Step
	var replacements []PathDraftStep
	if err := json.Unmarshal([]byte(keptJSON), &keptSnapshot); err != nil {
		return 0, err
	}
	if err := json.Unmarshal([]byte(replacementsJSON), &replacements); err != nil {
		return 0, err
	}
	goal, err := readPathGoal(ctx, tx, userID, goalID)
	if err != nil {
		return 0, err
	}
	if goal.PathVersion != baseVersion || !samePathCompletions(goal.Steps, keptSnapshot) {
		return 0, ErrPathChanged
	}
	if err := pathAdjustable(goal, mode == "extend"); err != nil {
		return 0, err
	}
	kept := completedPathSteps(goal.Steps)
	replacements, err = normalizedPathDraft(replacements)
	if err != nil {
		return 0, err
	}
	version := goal.PathVersion + 1
	milestones := goal.Milestones
	if mode == "extend" {
		milestones = milestones[1:]
	}
	milestonesJSON, err := json.Marshal(milestones)
	if err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO path_versions(goal_id,version,reason,feedback) VALUES(?,?,?,?)", goalID, version, reason, feedback)
	if err != nil {
		return 0, err
	}
	updated, err := tx.ExecContext(ctx, "UPDATE learning_goals SET path_version=?,pending_milestones=? WHERE id=? AND user_id=? AND path_version=?", version, string(milestonesJSON), goalID, userID, baseVersion)
	if err != nil {
		return 0, err
	}
	if changed, err := updated.RowsAffected(); err != nil {
		return 0, err
	} else if changed != 1 {
		return 0, ErrPathChanged
	}
	for i, step := range kept {
		if _, err := tx.ExecContext(ctx, "INSERT INTO path_version_steps(goal_id,version,step_id,position) VALUES(?,?,?,?)", goalID, version, step.ID, i+1); err != nil {
			return 0, err
		}
	}
	for i, step := range replacements {
		// The insertion trigger adds this stage to the new current membership.
		if _, err := tx.ExecContext(ctx, "INSERT INTO learning_steps(id,goal_id,position,title,description) VALUES(?,?,?,?,?)", rand.Text(), goalID, len(kept)+i+1, step.Title, step.Description); err != nil {
			return 0, err
		}
	}
	if _, err := tx.ExecContext(ctx, "UPDATE path_adjustments SET applied_version=? WHERE id=?", version, adjustmentID); err != nil {
		return 0, err
	}
	return version, tx.Commit()
}

func ListPathVersions(ctx context.Context, db *sql.DB, userID, goalID string) ([]PathVersion, error) {
	rows, err := db.QueryContext(ctx, `SELECT v.version,v.reason,v.feedback,strftime('%Y-%m-%dT%H:%M:%SZ',v.created_at),
		s.id,s.title,s.description,r.step_id IS NOT NULL,`+branchCount+`
		FROM path_versions v JOIN learning_goals g ON g.id=v.goal_id
		LEFT JOIN path_version_steps p ON p.goal_id=v.goal_id AND p.version=v.version
		LEFT JOIN learning_steps s ON s.id=p.step_id LEFT JOIN learning_records r ON r.step_id=s.id
		WHERE g.id=? AND g.user_id=? ORDER BY v.version DESC,p.position`, goalID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	versions := []PathVersion{}
	for rows.Next() {
		var version PathVersion
		var id, title, description sql.NullString
		var completed bool
		var children int
		if err := rows.Scan(&version.Version, &version.Reason, &version.Feedback, &version.CreatedAt, &id, &title, &description, &completed, &children); err != nil {
			return nil, err
		}
		if len(versions) == 0 || versions[len(versions)-1].Version != version.Version {
			version.Steps = []Step{}
			versions = append(versions, version)
		}
		if id.Valid {
			last := &versions[len(versions)-1]
			last.Steps = append(last.Steps, Step{ID: id.String, Title: title.String, Description: description.String, Completed: completed, BranchCount: children})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(versions) == 0 {
		return nil, sql.ErrNoRows
	}
	return versions, nil
}
