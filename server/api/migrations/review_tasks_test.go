package migrations

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func TestVersionFourReviewBackfillRequiresUniqueOwnedStageAndOriginalFormat(t *testing.T) {
	ctx := t.Context()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "version-four.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.ExecContext(ctx, initialSchema+memoryContextSchema+messageStepSchema+knowledgeCardsSchema); err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(ctx, `INSERT INTO users(id,session_token_hash) VALUES('learner',randomblob(32)),('other',randomblob(32));
	INSERT INTO learning_goals(id,user_id,client_request_id,input,status) VALUES
	('g1','learner','one','学 Go','active'),('g2','learner','two','复习旧目标','archived'),('g3','other','other','别人的目标','active');
	INSERT INTO learning_steps(id,goal_id,position,title,description) VALUES
	('unique-stage','g1',1,'唯一基础','任务'),('same-one','g1',2,'同名阶段','任务'),
	('collision','g1',3,'冲突标题','任务'),('format','g1',4,'格式','任务'),('empty','g1',5,'空','任务'),
	('same-two','g2',1,'同名阶段','任务'),('other-stage','g3',1,'唯一基础','任务');
	INSERT INTO memories(id,user_id,kind,key,content) VALUES
	('unique','learner','learning','review:唯一基础','复习「唯一基础」：我不明白这个概念'),
	('ambiguous','learner','learning','review:同名阶段','复习「同名阶段」：我还是不懂'),
	('missing','learner','learning','review:已消失','复习「已消失」：我不太明白'),
	('wrong-format','learner','learning','review:格式','我不太明白，原格式已被改动'),
	('empty-focus','learner','learning','review:空','复习「空」：'),
	('old-collision','learner','learning','review:冲突标题','复习「冲突标题」：我还不会'),
	('stable-collision','learner','learning','review-step:collision','保留已有的独立记忆'),
	('preference','learner','preference','review:唯一基础','复习「唯一基础」：偏好也不应绑定'),
	('other','other','learning','review:唯一基础','复习「唯一基础」：另一个人的困难');
	PRAGMA user_version=4;`)
	if err != nil {
		t.Fatal(err)
	}
	type memory struct{ key, content string }
	readMemories := func() map[string]memory {
		rows, err := db.QueryContext(ctx, "SELECT id,key,content FROM memories")
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		result := map[string]memory{}
		for rows.Next() {
			var id string
			var item memory
			if err := rows.Scan(&id, &item.key, &item.content); err != nil {
				t.Fatal(err)
			}
			result[id] = item
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return result
	}
	before := readMemories()
	if err = Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	after := readMemories()
	if len(after) != len(before) {
		t.Fatalf("migration removed or added memory text: before=%+v after=%+v", before, after)
	}
	for id, old := range before {
		wantKey := old.key
		if id == "unique" {
			wantKey = "review-step:unique-stage"
		} else if id == "other" {
			wantKey = "review-step:other-stage"
		}
		if after[id].key != wantKey || after[id].content != old.content {
			t.Fatalf("unexpected memory conversion for %s: %+v", id, after[id])
		}
	}
	rows, err := db.QueryContext(ctx, "SELECT memory_id,step_id,status,revision,reviewed_at FROM review_tasks ORDER BY memory_id")
	if err != nil {
		t.Fatal(err)
	}
	bound := map[string]string{}
	for rows.Next() {
		var id, step, status string
		var revision int
		var reviewedAt sql.NullString
		if err := rows.Scan(&id, &step, &status, &revision, &reviewedAt); err != nil {
			t.Fatal(err)
		}
		if status != "pending" || revision != 1 || reviewedAt.Valid {
			t.Fatalf("new review has prior results: %s %d %v", status, revision, reviewedAt)
		}
		bound[id] = step
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	if len(bound) != 2 || bound["unique"] != "unique-stage" || bound["other"] != "other-stage" {
		t.Fatalf("ambiguous, missing, changed or colliding memory was bound: %+v", bound)
	}
	if err = Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	var version int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil || version != 13 {
		t.Fatalf("version: %d %v", version, err)
	}
}
