package migrations

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func TestUpgradeExistingVersionOneMemory(t *testing.T) {
	ctx := t.Context()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "existing.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.ExecContext(ctx, initialSchema); err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(ctx, `INSERT INTO users(id,session_token_hash) VALUES ('learner',randomblob(32));
	INSERT INTO memories(id,user_id,kind,key,content) VALUES('m','learner','preference','style','先举例');
	INSERT INTO learning_goals(id,user_id,client_request_id,input) VALUES('g','learner','key','学 Go');
	INSERT INTO conversations(id,user_id,goal_id) VALUES('c','learner','g');
	INSERT INTO messages(id,conversation_id,request_id,role,content,status) VALUES('old','c','old-key','user','继续','completed');
	PRAGMA user_version=1;`)
	if err != nil {
		t.Fatal(err)
	}
	if err = Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	var after, version int
	var content string
	if err = db.QueryRowContext(ctx, "SELECT u.context_after_sequence,m.content FROM users u JOIN memories m ON m.user_id=u.id WHERE u.id='learner'").Scan(&after, &content); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	var legacyStep sql.NullString
	if err = db.QueryRowContext(ctx, "SELECT step_id FROM messages WHERE id='old'").Scan(&legacyStep); err != nil {
		t.Fatal(err)
	}
	if version != 17 || after != 0 || content != "先举例" || legacyStep.Valid {
		t.Fatalf("unexpected upgraded data: %d %d %q", version, after, content)
	}
}

func TestUpgradeVersionThreePreservesCardSourceMessages(t *testing.T) {
	ctx := t.Context()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "version-three.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.ExecContext(ctx, initialSchema+memoryContextSchema+messageStepSchema); err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(ctx, `INSERT INTO users(id,session_token_hash) VALUES('learner',randomblob(32));
	INSERT INTO learning_goals(id,user_id,client_request_id,input) VALUES('g','learner','key','学 Go');
	INSERT INTO learning_steps(id,goal_id,position,title,description) VALUES('stage','g',1,'Channel','同步练习');
	INSERT INTO conversations(id,user_id,goal_id) VALUES('c','learner','g');
	INSERT INTO messages(id,conversation_id,request_id,role,content,status)
	VALUES('legacy','c','old-key','assistant','旧回复正文','completed');
	INSERT INTO source_refs(id,message_id,title,excerpt,url) VALUES('ref','legacy','知乎原文','摘要','https://www.zhihu.com/question/1');
	PRAGMA user_version=3;`)
	if err != nil {
		t.Fatal(err)
	}
	if err = Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	var version, references int
	var content string
	var stepID, replyToID sql.NullString
	if err = db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRowContext(ctx, "SELECT content,step_id,reply_to_id FROM messages WHERE id='legacy'").Scan(&content, &stepID, &replyToID); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM source_refs WHERE message_id='legacy'").Scan(&references); err != nil {
		t.Fatal(err)
	}
	if version != 17 || content != "旧回复正文" || stepID.Valid || replyToID.Valid || references != 1 {
		t.Fatalf("upgraded history changed: version=%d content=%q step=%v reply_to=%v references=%d", version, content, stepID, replyToID, references)
	}
	var sourceURL, knowledgeBase string
	if err = db.QueryRowContext(ctx, "SELECT url,knowledge_base FROM source_refs WHERE id='ref'").Scan(&sourceURL, &knowledgeBase); err != nil ||
		sourceURL != "https://www.zhihu.com/question/1" || knowledgeBase != "" {
		t.Fatalf("upgraded source changed: %q %q %v", sourceURL, knowledgeBase, err)
	}
	if _, err = db.ExecContext(ctx, "INSERT INTO knowledge_cards(id,message_id,title) VALUES('card','legacy','学 Go')"); err != nil {
		t.Fatal(err)
	}
	if err = Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	var cards int
	if err = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM knowledge_cards WHERE message_id='legacy'").Scan(&cards); err != nil || cards != 1 {
		t.Fatalf("reapplying migration changed saved cards: %d %v", cards, err)
	}
}
