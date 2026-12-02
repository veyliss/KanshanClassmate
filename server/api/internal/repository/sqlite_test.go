package repository

import (
	"path/filepath"
	"testing"
)

func TestMigrationPreservesOwnershipAndAwardsAcrossRestarts(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "new directory", "test#1.db")
	db, err := OpenSQLite(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO users (id, session_token_hash) VALUES ('u1', randomblob(32)), ('u2', randomblob(32));
		INSERT INTO learning_goals (id, user_id, client_request_id, input) VALUES ('g1', 'u1', 'r1', '学习 Go');
		INSERT INTO learning_steps (id, goal_id, position, title, description) VALUES ('s1', 'g1', 1, '基础', '认识类型');
		INSERT INTO learning_records (step_id, xp_awarded) VALUES ('s1', 10);
	`)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = OpenSQLite(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if _, err := db.ExecContext(ctx, "INSERT INTO conversations (id, user_id, goal_id) VALUES ('c1', 'u2', 'g1')"); err == nil {
		t.Fatal("conversation accepted a goal owned by another user")
	}
	_, err = db.ExecContext(ctx, "INSERT INTO learning_records (step_id, xp_awarded) VALUES ('s1', 10) ON CONFLICT(step_id) DO NOTHING")
	if err != nil {
		t.Fatal(err)
	}
	var xp int
	if err := db.QueryRowContext(ctx, "SELECT SUM(xp_awarded) FROM learning_records").Scan(&xp); err != nil || xp != 10 {
		t.Fatalf("XP after retry: got %d, want 10 (error: %v)", xp, err)
	}
}
