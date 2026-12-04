package repository

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
)

type Branch struct {
	ID          string `json:"id"`
	ParentID    string `json:"parent_id"`
	Title       string `json:"title"`
	SourceID    string `json:"source_id,omitempty"`
	BranchCount int    `json:"branch_count"`
}

type BranchAncestor struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	SourceID string `json:"source_id,omitempty"`
}

type BranchLocation struct {
	Branch
	Ancestors []BranchAncestor `json:"ancestors"`
}

var ErrBranchConflict = errors.New("branch request key belongs to another input")

const branchCount = "(SELECT COUNT(*) FROM learning_steps child WHERE child.branch_parent_id=s.id)"

const branchSelect = `SELECT s.id,s.branch_parent_id,s.title,COALESCE(s.branch_source_id,''),` + branchCount +
	` FROM learning_steps s JOIN learning_goals g ON g.id=s.goal_id
	WHERE g.user_id=? AND g.id=? AND s.branch_parent_id IS NOT NULL`

func scanBranch(row interface{ Scan(...any) error }) (Branch, error) {
	var item Branch
	err := row.Scan(&item.ID, &item.ParentID, &item.Title, &item.SourceID, &item.BranchCount)
	return item, err
}

func ListBranches(ctx context.Context, db *sql.DB, userID, goalID, parentID string) ([]Branch, error) {
	var parent string
	err := db.QueryRowContext(ctx, `SELECT s.id FROM learning_steps s JOIN learning_goals g ON g.id=s.goal_id
		WHERE g.user_id=? AND g.id=? AND s.id=?`, userID, goalID, parentID).Scan(&parent)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, branchSelect+" AND s.branch_parent_id=? ORDER BY s.rowid", userID, goalID, parent)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Branch{}
	for rows.Next() {
		item, err := scanBranch(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func readBranch(ctx context.Context, tx *sql.Tx, userID, goalID, id string) (BranchLocation, error) {
	item, err := scanBranch(tx.QueryRowContext(ctx, branchSelect+" AND s.id=?", userID, goalID, id))
	location := BranchLocation{Branch: item, Ancestors: []BranchAncestor{}}
	if err != nil {
		return location, err
	}
	rows, err := tx.QueryContext(ctx, `WITH RECURSIVE ancestors(id,title,parent,source,depth) AS (
		SELECT id,title,branch_parent_id,branch_source_id,1 FROM learning_steps WHERE id=? AND goal_id=?
		UNION ALL
		SELECT s.id,s.title,s.branch_parent_id,s.branch_source_id,a.depth+1 FROM ancestors a
		JOIN learning_steps s ON s.id=a.parent AND s.goal_id=?
	) SELECT id,title,COALESCE(source,'') FROM ancestors ORDER BY depth DESC`, item.ParentID, goalID, goalID)
	if err != nil {
		return location, err
	}
	defer rows.Close()
	for rows.Next() {
		var ancestor BranchAncestor
		if err := rows.Scan(&ancestor.ID, &ancestor.Title, &ancestor.SourceID); err != nil {
			return location, err
		}
		location.Ancestors = append(location.Ancestors, ancestor)
	}
	return location, rows.Err()
}

func ReadBranch(ctx context.Context, db *sql.DB, userID, goalID, id string) (BranchLocation, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return BranchLocation{}, err
	}
	defer tx.Rollback()
	return readBranch(ctx, tx, userID, goalID, id)
}

func CreateBranch(ctx context.Context, db *sql.DB, userID, goalID, parentID, key, question, sourceID string) (BranchLocation, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return BranchLocation{}, err
	}
	defer tx.Rollback()
	var parent, conversation string
	err = tx.QueryRowContext(ctx, `SELECT s.id,c.id FROM learning_steps s JOIN learning_goals g ON g.id=s.goal_id
		JOIN conversations c ON c.goal_id=g.id AND c.user_id=g.user_id
		WHERE g.user_id=? AND g.id=? AND s.id=?`, userID, goalID, parentID).Scan(&parent, &conversation)
	if err != nil {
		return BranchLocation{}, err
	}
	if sourceID != "" {
		err = tx.QueryRowContext(ctx, `SELECT content FROM messages WHERE conversation_id=? AND step_id=? AND role='user' AND id=?`,
			conversation, parent, sourceID).Scan(&question)
		if err != nil {
			return BranchLocation{}, err
		}
	}
	existing, err := scanBranch(tx.QueryRowContext(ctx, branchSelect+" AND s.branch_request_id=?", userID, goalID, key))
	if err == nil {
		if existing.ParentID != parent || existing.Title != question || existing.SourceID != sourceID {
			return BranchLocation{}, ErrBranchConflict
		}
		return readBranch(ctx, tx, userID, goalID, existing.ID)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return BranchLocation{}, err
	}
	if sourceID != "" {
		existing, err = scanBranch(tx.QueryRowContext(ctx, branchSelect+" AND s.branch_parent_id=? AND s.branch_source_id=?", userID, goalID, parent, sourceID))
		if err == nil {
			return readBranch(ctx, tx, userID, goalID, existing.ID)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return BranchLocation{}, err
		}
	}
	id := rand.Text()
	_, err = tx.ExecContext(ctx, `INSERT INTO learning_steps(id,goal_id,position,title,description,branch_parent_id,branch_source_id,branch_request_id)
		VALUES(?,?,1,?,?,?,NULLIF(?,''),?)`, id, goalID, question, question, parent, sourceID, key)
	if err != nil {
		return BranchLocation{}, err
	}
	item, err := readBranch(ctx, tx, userID, goalID, id)
	if err != nil {
		return BranchLocation{}, err
	}
	return item, tx.Commit()
}
