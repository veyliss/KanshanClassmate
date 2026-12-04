package migrations

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func TestVersionFiveCompanionMigrationPreservesExistingAppData(t *testing.T) {
	ctx := t.Context()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "version-five.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.ExecContext(ctx, initialSchema+memoryContextSchema+messageStepSchema+knowledgeCardsSchema+reviewTasksSchema); err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(ctx, `INSERT INTO users(id,session_token_hash,context_after_sequence) VALUES('learner',randomblob(32),1);
	INSERT INTO learning_goals(id,user_id,client_request_id,input) VALUES('goal','learner','request','学 Go');
	INSERT INTO learning_steps(id,goal_id,position,title,description) VALUES('step','goal',1,'Channel','同步练习');
	INSERT INTO conversations(id,user_id,goal_id) VALUES('chat','learner','goal');
	INSERT INTO messages(id,conversation_id,request_id,step_id,role,content,status,companion_state)
	VALUES('reply','chat','turn','step','assistant','今天先休息','completed','sleepy');
	INSERT INTO source_refs(id,message_id,title,excerpt,url) VALUES('source','reply','原文','摘要','https://www.zhihu.com/question/1');
	INSERT INTO knowledge_cards(id,message_id,title) VALUES('card','reply','Channel');
	INSERT INTO memories(id,user_id,kind,key,content) VALUES('memory','learner','learning','review-step:step','复习「Channel」：我不明白');
	INSERT INTO review_tasks(memory_id,step_id) VALUES('memory','step');
	INSERT INTO learning_records(step_id,xp_awarded) VALUES('step',10);
	PRAGMA user_version=5;`)
	if err != nil {
		t.Fatal(err)
	}
	if err := Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	var version, goals, sources, cards, reviews, xp, settings, after int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM learning_goals),(SELECT COUNT(*) FROM source_refs),
		(SELECT COUNT(*) FROM knowledge_cards),(SELECT COUNT(*) FROM review_tasks),(SELECT SUM(xp_awarded) FROM learning_records),
		(SELECT COUNT(*) FROM companion_settings),context_after_sequence FROM users WHERE id='learner'`).
		Scan(&goals, &sources, &cards, &reviews, &xp, &settings, &after); err != nil {
		t.Fatal(err)
	}
	if version != 13 || goals != 1 || sources != 1 || cards != 1 || reviews != 1 || xp != 10 || settings != 0 || after != 1 {
		t.Fatalf("migration changed existing app data: version=%d goals=%d sources=%d cards=%d reviews=%d xp=%d settings=%d after=%d", version, goals, sources, cards, reviews, xp, settings, after)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO companion_settings(user_id) VALUES('learner')"); err != nil {
		t.Fatal(err)
	}
	if err := Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	var enabled, dnd, resting bool
	var last sql.NullString
	if err := db.QueryRowContext(ctx, "SELECT greetings_enabled,do_not_disturb,resting,last_greeted_at FROM companion_settings WHERE user_id='learner'").
		Scan(&enabled, &dnd, &resting, &last); err != nil || !enabled || dnd || resting || last.Valid {
		t.Fatalf("unexpected defaults: enabled=%v dnd=%v resting=%v last=%v error=%v", enabled, dnd, resting, last, err)
	}
}
