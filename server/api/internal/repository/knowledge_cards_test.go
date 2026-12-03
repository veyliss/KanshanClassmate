package repository

import (
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"kanshan.local/api/internal/provider"
)

func knowledgeCardFixture(t *testing.T) (*sql.DB, string, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "cards.db")
	db, err := OpenSQLite(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	content := strings.Repeat("山🙂", 100)
	_, err = db.ExecContext(t.Context(), `
	INSERT INTO users(id,session_token_hash) VALUES('learner',randomblob(32)),('other',randomblob(32));
	INSERT INTO learning_goals(id,user_id,client_request_id,input) VALUES
	('goal','learner','first','学 Go'),('legacy-goal','learner','legacy','旧学习目标'),('foreign-goal','other','other','别人的目标');
	INSERT INTO learning_steps(id,goal_id,position,title,description) VALUES
	('stage','goal',1,'Channel 的同步机制','完成同步练习'),('foreign-stage','foreign-goal',1,'别人的阶段','不应关联');
	INSERT INTO conversations(id,user_id,goal_id) VALUES
	('chat','learner','goal'),('legacy-chat','learner','legacy-goal'),('foreign-chat','other','foreign-goal');
	INSERT INTO messages(id,conversation_id,request_id,step_id,role,content,status) VALUES
	('answer','chat','answer','stage','assistant',?,'completed'),
	('legacy','legacy-chat','legacy',NULL,'assistant','旧回复原文','completed'),
	('foreign','foreign-chat','foreign','foreign-stage','assistant','别人的回复','completed'),
	('question','chat','question','stage','user','用户消息','completed'),
	('empty','chat','empty','stage','assistant','','completed'),
	('whitespace','chat','whitespace','stage','assistant',?,'completed'),
	('failed','chat','failed','stage','assistant','失败的草稿','failed'),
	('streaming','chat','streaming','stage','assistant','仍在生成','streaming'),
	('wrong-stage','chat','wrong-stage','foreign-stage','assistant','错误归属的阶段','completed');
	INSERT INTO source_refs(id,message_id,title,excerpt,url) VALUES
	('ref-1','answer','原文一','摘要一','https://www.zhihu.com/question/1?utm_source=openapi'),
	('ref-2','answer','原文二','摘要二','https://www.zhihu.com/question/2');`, content, "\t\n\u3000 ")
	if err != nil {
		t.Fatal(err)
	}
	return db, path, content
}

func TestKnowledgeCardsPreserveMessagesOwnershipAndReopen(t *testing.T) {
	db, path, content := knowledgeCardFixture(t)
	ctx := t.Context()
	card, err := SaveKnowledgeCard(ctx, db, "learner", "answer")
	if err != nil {
		t.Fatal(err)
	}
	if card.ID == "" || card.MessageID != "answer" || card.GoalID != "goal" || card.StepID != "stage" || card.Title != "Channel 的同步机制" || card.CreatedAt == "" {
		t.Fatalf("wrong saved identity: %+v", card)
	}
	if card.Content != content || !utf8.ValidString(card.Excerpt) || utf8.RuneCountInString(card.Excerpt) != 160 || card.Excerpt != string([]rune(content)[:160]) {
		t.Fatalf("reply or Unicode excerpt changed: %+v", card)
	}
	if len(card.Sources) != 2 || card.Sources[0].ID != "ref-1" || card.Sources[1].ID != "ref-2" || card.Sources[0].Provider != "zhihu" || card.Sources[0].URL != "https://www.zhihu.com/question/1?utm_source=openapi" {
		t.Fatalf("original sources changed: %+v", card.Sources)
	}
	repeated, err := SaveKnowledgeCard(ctx, db, "learner", "answer")
	if err != nil || !reflect.DeepEqual(card, repeated) {
		t.Fatalf("save was not idempotent: %+v %v", repeated, err)
	}
	legacy, err := SaveKnowledgeCard(ctx, db, "learner", "legacy")
	if err != nil || legacy.Title != "旧学习目标" || legacy.StepID != "" || legacy.Content != "旧回复原文" || legacy.Sources == nil || len(legacy.Sources) != 0 {
		t.Fatalf("legacy message: %+v %v", legacy, err)
	}
	all, err := ListKnowledgeCards(ctx, db, "learner", "")
	if err != nil || len(all) != 2 || all[0].ID != legacy.ID || all[1].ID != card.ID {
		t.Fatalf("newest-first list: %+v %v", all, err)
	}
	filtered, err := ListKnowledgeCards(ctx, db, "learner", "goal")
	if err != nil || len(filtered) != 1 || filtered[0].ID != card.ID {
		t.Fatalf("goal filter: %+v %v", filtered, err)
	}
	foreign, err := ListKnowledgeCards(ctx, db, "other", "goal")
	if err != nil || foreign == nil || len(foreign) != 0 {
		t.Fatalf("foreign goal exposed cards: %+v %v", foreign, err)
	}
	if _, err := ReadKnowledgeCard(ctx, db, "other", card.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("foreign read: %v", err)
	}
	if err := DeleteKnowledgeCard(ctx, db, "other", card.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE learning_steps SET title='调整后的阶段标题' WHERE id='stage'"); err != nil {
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
	restored, err := ReadKnowledgeCard(ctx, db, "learner", card.ID)
	if err != nil || !reflect.DeepEqual(card, restored) {
		t.Fatalf("reopen changed saved content, title or sources: %+v %v", restored, err)
	}
	for range 2 {
		if err := DeleteKnowledgeCard(ctx, db, "learner", card.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ReadKnowledgeCard(ctx, db, "learner", card.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("deleted card is readable: %v", err)
	}
	var savedContent string
	var references int
	if err := db.QueryRowContext(ctx, "SELECT content FROM messages WHERE id='answer'").Scan(&savedContent); err != nil || savedContent != content {
		t.Fatalf("card deletion changed original message: %q %v", savedContent, err)
	}
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM source_refs WHERE message_id='answer'").Scan(&references); err != nil || references != 2 {
		t.Fatalf("card deletion changed original references: %d %v", references, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = OpenSQLite(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	filtered, err = ListKnowledgeCards(ctx, db, "learner", "goal")
	if err != nil || len(filtered) != 0 {
		t.Fatalf("deleted card returned after reopen: %+v %v", filtered, err)
	}
}

func TestKnowledgeCardsRejectUnownedOrUnfinishedMessages(t *testing.T) {
	db, _, _ := knowledgeCardFixture(t)
	for _, messageID := range []string{"missing", "foreign", "question", "empty", "whitespace", "failed", "streaming", "wrong-stage"} {
		t.Run(messageID, func(t *testing.T) {
			if _, err := SaveKnowledgeCard(t.Context(), db, "learner", messageID); !errors.Is(err, sql.ErrNoRows) {
				t.Fatalf("ineligible message was accepted: %v", err)
			}
		})
	}
	if _, err := SaveKnowledgeCard(t.Context(), db, "other", "answer"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("foreign owner saved a card: %v", err)
	}
	cards, err := ListKnowledgeCards(t.Context(), db, "learner", "")
	if err != nil || cards == nil || len(cards) != 0 {
		t.Fatalf("rejected saves left records: %+v %v", cards, err)
	}
}

func TestLibrarySourcesKeepTheirOrderInHistoryAndCards(t *testing.T) {
	db, _, _ := knowledgeCardFixture(t)
	ctx := t.Context()
	sources := []provider.Source{
		{Title: "无缓冲通道讲义", Excerpt: "发送等待读取。", KnowledgeBase: "Go 并发专题", Provider: "zhihu"},
		{Title: "Go 语言规范", Excerpt: "通道类型。", URL: "https://go.dev/ref/spec?utm_medium=library#Channel_types", KnowledgeBase: "Go 并发专题", Provider: "zhihu"},
	}
	if err := SaveChatSources(ctx, db, "answer", sources); err != nil {
		t.Fatal(err)
	}
	history, err := ChatHistory(ctx, db, "learner", "chat")
	if err != nil {
		t.Fatal(err)
	}
	var saved []provider.Source
	for _, message := range history {
		if message.ID == "answer" {
			saved = message.Sources
			break
		}
	}
	if len(saved) != 4 || saved[0].KnowledgeBase != "" || !reflect.DeepEqual(saved[2:], sources) {
		t.Fatalf("history lost source order or evidence: %+v", saved)
	}
	card, err := SaveKnowledgeCard(ctx, db, "learner", "answer")
	if err != nil || !reflect.DeepEqual(card.Sources, saved) {
		t.Fatalf("card lost the original citations: %+v %v", card.Sources, err)
	}
}

func TestKnowledgeCardConcurrentSaveUsesOneRecord(t *testing.T) {
	db, path, _ := knowledgeCardFixture(t)
	second, err := OpenSQLite(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	connections := []*sql.DB{db, second}
	type result struct {
		card KnowledgeCard
		err  error
	}
	const requests = 12
	results := make(chan result, requests)
	for i := range requests {
		go func(db *sql.DB) {
			card, err := SaveKnowledgeCard(t.Context(), db, "learner", "answer")
			results <- result{card, err}
		}(connections[i%len(connections)])
	}
	var id string
	for range requests {
		saved := <-results
		if saved.err != nil {
			t.Fatal(saved.err)
		}
		if id == "" {
			id = saved.card.ID
		}
		if saved.card.ID != id || saved.card.MessageID != "answer" || len(saved.card.Sources) != 2 {
			t.Fatalf("concurrent save diverged: %+v", saved.card)
		}
	}
	var records int
	if err := db.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM knowledge_cards").Scan(&records); err != nil || records != 1 {
		t.Fatalf("concurrent saves created %d records: %v", records, err)
	}
}
