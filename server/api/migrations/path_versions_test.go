package migrations

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

func versionSixPathFixture(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "version-six.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	_, err = db.ExecContext(t.Context(), initialSchema+memoryContextSchema+messageStepSchema+knowledgeCardsSchema+reviewTasksSchema+companionSettingsSchema)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(t.Context(), `INSERT INTO users(id,session_token_hash) VALUES('learner',randomblob(32));
	INSERT INTO learning_goals(id,user_id,client_request_id,input) VALUES('goal','learner','request','学 Go');
	INSERT INTO learning_steps(id,goal_id,position,title,description) VALUES
	('old-1','goal',1,'原阶段1','任务1'),('old-2','goal',2,'原阶段2','任务2'),('old-3','goal',3,'原阶段3','任务3');
	INSERT INTO conversations(id,user_id,goal_id) VALUES('chat','learner','goal');
	INSERT INTO messages(id,conversation_id,request_id,step_id,role,content,status) VALUES
	('question','chat','turn','old-2','user','我不理解','completed'),('reply','chat','turn','old-2','assistant','保留的讲解','completed');
	INSERT INTO source_refs(id,message_id,title,excerpt,url) VALUES('source','reply','知乎原文','摘要','https://www.zhihu.com/question/1');
	INSERT INTO knowledge_cards(id,message_id,title) VALUES('card','reply','原阶段2');
	INSERT INTO memories(id,user_id,kind,key,content) VALUES('memory','learner','learning','review-step:old-2','复习「原阶段2」：我不理解');
	INSERT INTO review_tasks(memory_id,step_id) VALUES('memory','old-2');
	INSERT INTO learning_records(step_id,xp_awarded) VALUES('old-1',10);
	INSERT INTO companion_settings(user_id,greetings_enabled,do_not_disturb,resting,last_greeted_at)
	VALUES('learner',0,1,1,'2026-12-03T09:00:00.123456789Z');
	PRAGMA user_version=6;
	PRAGMA foreign_keys=ON;`)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func assertPathMigrationForeignKeys(t *testing.T, db *sql.DB, version int) {
	t.Helper()
	var actualVersion, enabled int
	if err := db.QueryRowContext(t.Context(), "PRAGMA user_version").Scan(&actualVersion); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(t.Context(), "PRAGMA foreign_keys").Scan(&enabled); err != nil {
		t.Fatal(err)
	}
	if actualVersion != version || enabled != 1 {
		t.Fatalf("migration version/FK state: version=%d foreign_keys=%d", actualVersion, enabled)
	}
}

func TestVersionSevenPreservesAllStageReferencesAndSeedsMembership(t *testing.T) {
	db := versionSixPathFixture(t)
	ctx := t.Context()
	if err := Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	assertPathMigrationForeignKeys(t, db, 17)
	var version, steps, members, xp int
	if err := db.QueryRowContext(ctx, `SELECT path_version,(SELECT COUNT(*) FROM learning_steps),
		(SELECT COUNT(*) FROM path_version_steps WHERE goal_id='goal' AND version=1),
		(SELECT SUM(xp_awarded) FROM learning_records) FROM learning_goals WHERE id='goal'`).Scan(&version, &steps, &members, &xp); err != nil {
		t.Fatal(err)
	}
	if version != 1 || steps != 3 || members != 3 || xp != 10 {
		t.Fatalf("initial path/results changed: version=%d steps=%d members=%d xp=%d", version, steps, members, xp)
	}
	var messageStep, sourceMessage, cardMessage, reviewStep, memoryText, lastGreeting string
	if err := db.QueryRowContext(ctx, `SELECT m.step_id,s.message_id,k.message_id,r.step_id,mem.content,c.last_greeted_at
		FROM messages m JOIN source_refs s ON s.message_id=m.id JOIN knowledge_cards k ON k.message_id=m.id
		JOIN review_tasks r ON r.step_id=m.step_id JOIN memories mem ON mem.id=r.memory_id
		JOIN companion_settings c ON c.user_id=mem.user_id WHERE m.id='reply'`).
		Scan(&messageStep, &sourceMessage, &cardMessage, &reviewStep, &memoryText, &lastGreeting); err != nil {
		t.Fatal(err)
	}
	if messageStep != "old-2" || sourceMessage != "reply" || cardMessage != "reply" || reviewStep != "old-2" || memoryText != "复习「原阶段2」：我不理解" || lastGreeting != "2026-12-03T09:00:00.123456789Z" {
		t.Fatal("rebuilding stages changed an existing message, citation, card, review or setting")
	}
	// New current stages may reuse old ordinal positions without replacing old IDs.
	_, err := db.ExecContext(ctx, `INSERT INTO path_versions(goal_id,version,reason,feedback) VALUES('goal',2,'调整','反馈');
	UPDATE learning_goals SET path_version=2 WHERE id='goal';
	INSERT INTO path_version_steps(goal_id,version,step_id,position) VALUES('goal',2,'old-1',1);
	INSERT INTO learning_steps(id,goal_id,position,title,description) VALUES
	('new-2','goal',2,'新阶段2','新任务'),('new-3','goal',3,'新阶段3','新任务');
	INSERT INTO learning_goals(id,user_id,client_request_id,input) VALUES('seed','learner','seed','直接SQL目标');
	INSERT INTO learning_steps(id,goal_id,position,title,description) VALUES('seed-step','seed',1,'直接SQL阶段','任务');`)
	if err != nil {
		t.Fatal(err)
	}
	var oldCount, currentCount, seeded int
	if err := db.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM path_version_steps WHERE goal_id='goal' AND version=1),
		(SELECT COUNT(*) FROM path_version_steps WHERE goal_id='goal' AND version=2),
		(SELECT COUNT(*) FROM path_version_steps WHERE goal_id='seed' AND version=1)`).Scan(&oldCount, &currentCount, &seeded); err != nil {
		t.Fatal(err)
	}
	if oldCount != 3 || currentCount != 3 || seeded != 1 {
		t.Fatalf("version membership or SQL seed triggers failed: old=%d current=%d seed=%d", oldCount, currentCount, seeded)
	}
	rows, err := db.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		t.Fatal(err)
	}
	if rows.Next() {
		t.Fatal("migration left a broken foreign key")
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	if err := Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	assertPathMigrationForeignKeys(t, db, 17)
	if _, err := db.ExecContext(ctx, "INSERT INTO learning_records(step_id,xp_awarded) VALUES('missing',10)"); err == nil {
		t.Fatal("the migrated connection stopped enforcing foreign keys")
	}
}

func TestFailedPathMigrationRollsBackAndRestoresForeignKeys(t *testing.T) {
	db := versionSixPathFixture(t)
	ctx := t.Context()
	if _, err := db.ExecContext(ctx, "PRAGMA foreign_keys=OFF; UPDATE messages SET step_id='missing' WHERE id='reply'; PRAGMA foreign_keys=ON"); err != nil {
		t.Fatal(err)
	}
	if err := Apply(ctx, db); err == nil || !strings.Contains(err.Error(), "foreign key violation") {
		t.Fatalf("invalid preexisting reference was committed: %v", err)
	}
	assertPathMigrationForeignKeys(t, db, 6)
	var versions int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='path_versions'").Scan(&versions); err != nil || versions != 0 {
		t.Fatalf("failed migration left new tables: %d %v", versions, err)
	}
	var unexpectedVersion int
	if err := db.QueryRowContext(ctx, "SELECT path_version FROM learning_goals LIMIT 1").Scan(&unexpectedVersion); err == nil {
		t.Fatal("failed migration left the current-version column")
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO learning_steps(id,goal_id,position,title,description) VALUES('duplicate','goal',1,'重复','任务')"); err == nil {
		t.Fatal("failed migration did not restore the original stage table")
	}
	if _, err := db.ExecContext(ctx, "UPDATE messages SET step_id='old-2' WHERE id='reply'"); err != nil {
		t.Fatal(err)
	}
	if err := Apply(ctx, db); err != nil {
		t.Fatalf("repaired database could not retry the migration: %v", err)
	}
	assertPathMigrationForeignKeys(t, db, 17)
}

func TestDynamicPathPositionsPreserveVersionNineHistory(t *testing.T) {
	db := versionSixPathFixture(t)
	ctx := t.Context()
	_, err := db.ExecContext(ctx, "PRAGMA foreign_keys=OFF;\n"+learningPathVersionsSchema+messageReplyReferenceSchema+sourceKnowledgeBaseSchema+`
	PRAGMA user_version=9;
	PRAGMA foreign_keys=ON;
	INSERT INTO path_versions(goal_id,version,reason,feedback) VALUES('goal',2,'调整','反馈');
	UPDATE learning_goals SET path_version=2 WHERE id='goal';
	INSERT INTO path_version_steps(goal_id,version,step_id,position) VALUES('goal',2,'old-1',1);
	INSERT INTO learning_steps(id,goal_id,position,title,description) VALUES('current-2','goal',2,'新阶段','任务');
	UPDATE messages SET reply_to_id='question' WHERE id='reply';
	UPDATE source_refs SET knowledge_base='Go 专题' WHERE id='source';`)
	if err != nil {
		t.Fatal(err)
	}
	if err := Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	assertPathMigrationForeignKeys(t, db, 17)

	_, err = db.ExecContext(ctx, `
		WITH RECURSIVE positions(position) AS (
			SELECT 3 UNION ALL SELECT position + 1 FROM positions WHERE position < 8
		)
		INSERT INTO learning_steps(id,goal_id,position,title,description)
		SELECT 'current-' || position, 'goal', position, '新阶段', '任务' FROM positions`)
	if err != nil {
		t.Fatal(err)
	}
	var oldPath, currentPath string
	var currentVersion int
	if err := db.QueryRowContext(ctx, `SELECT path_version,
		(SELECT group_concat(step_id || ':' || position, ',' ORDER BY position) FROM path_version_steps WHERE goal_id='goal' AND version=1),
		(SELECT group_concat(step_id || ':' || position, ',' ORDER BY position) FROM path_version_steps WHERE goal_id='goal' AND version=2)
		FROM learning_goals WHERE id='goal'`).Scan(&currentVersion, &oldPath, &currentPath); err != nil {
		t.Fatal(err)
	}
	if currentVersion != 2 || oldPath != "old-1:1,old-2:2,old-3:3" || currentPath != "old-1:1,current-2:2,current-3:3,current-4:4,current-5:5,current-6:6,current-7:7,current-8:8" {
		t.Fatalf("unexpected path snapshots: active=%d old=%q current=%q", currentVersion, oldPath, currentPath)
	}

	var preserved int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages m
		JOIN learning_steps s ON s.id=m.step_id JOIN review_tasks r ON r.step_id=s.id
		JOIN source_refs sr ON sr.message_id=m.id JOIN knowledge_cards k ON k.message_id=m.id
		JOIN learning_records xp ON xp.step_id='old-1'
		WHERE m.id='reply' AND m.reply_to_id='question' AND s.id='old-2' AND r.memory_id='memory'
		AND sr.id='source' AND sr.knowledge_base='Go 专题' AND k.id='card' AND xp.xp_awarded=10`).Scan(&preserved); err != nil {
		t.Fatal(err)
	}
	if preserved != 1 {
		t.Fatal("migration changed historical stage progress, replies, cards, sources or reviews")
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO learning_steps(id,goal_id,position,title,description)
		VALUES('zero','goal',0,'无效阶段','任务')`); err == nil {
		t.Fatal("stage position zero was accepted")
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO path_version_steps(goal_id,version,step_id,position)
		VALUES('goal',2,'old-2',-1)`); err == nil {
		t.Fatal("negative position in a path version was accepted")
	}
}
