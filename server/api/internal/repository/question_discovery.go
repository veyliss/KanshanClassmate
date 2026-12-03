package repository

import (
	"context"
	"database/sql"
)

// ReadStageTitles also accepts stages from earlier versions of the owner's learning path.
func ReadStageTitles(ctx context.Context, db *sql.DB, userID, goalID, stepID string) (goal, stage string, err error) {
	err = db.QueryRowContext(ctx, `SELECT g.input, s.title
		FROM learning_goals g JOIN learning_steps s ON s.goal_id=g.id
		WHERE g.user_id=? AND g.id=? AND s.id=?`, userID, goalID, stepID).Scan(&goal, &stage)
	return goal, stage, err
}
