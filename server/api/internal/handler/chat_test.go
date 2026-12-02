package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"kanshan.local/api/internal/provider"
	"kanshan.local/api/internal/repository"
)

type teachingProbe struct {
	calls      int
	searches   int
	fail       bool
	lastPrompt []provider.Turn
	lastSearch string
}

func (p *teachingProbe) Search(_ context.Context, query string) ([]provider.Source, error) {
	p.searches++
	p.lastSearch = query
	return []provider.Source{{ID: "upstream", Provider: "zhihu", Title: "Channel 的同步机制", Excerpt: "示例摘要", URL: "https://www.zhihu.com/question/123"}}, nil
}
func (p *teachingProbe) Teach(_ context.Context, turns []provider.Turn, send func(string) error) error {
	p.calls++
	p.lastPrompt = turns
	if err := send("先来看一个例子。"); err != nil {
		return err
	}
	if p.fail {
		return &provider.Error{Code: "model_unavailable", Message: "暂时无法连接模型。"}
	}
	return send("你会怎么处理？")
}

type lessonFixture struct {
	db      *sql.DB
	router  *gin.Engine
	teacher *teachingProbe
}

func newLessonFixture(t *testing.T) *lessonFixture {
	t.Helper()
	db, err := repository.OpenSQLite(t.Context(), filepath.Join(t.TempDir(), "chat.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	_, err = db.Exec(`INSERT INTO users(id,session_token_hash) VALUES('owner',randomblob(32)),('other',randomblob(32));
	INSERT INTO learning_goals(id,user_id,client_request_id,input) VALUES('goal','owner','key','学 Go 并发');
	INSERT INTO learning_steps(id,goal_id,position,title,description) VALUES('s1','goal',1,'Channel','写一个同步的例子');
	INSERT INTO conversations(id,user_id,goal_id) VALUES('chat','owner','goal');`)
	if err != nil {
		t.Fatal(err)
	}
	f := &lessonFixture{db, gin.New(), &teachingProbe{}}
	api := chatAPI{db, f.teacher}
	f.router.Use(func(c *gin.Context) { c.Set("user_id", c.GetHeader("X-Test-User")); c.Next() })
	f.router.GET("/:conversation_id", api.history)
	f.router.POST("/:conversation_id", api.reply)
	return f
}

func (f *lessonFixture) post(t *testing.T, user, key, content string) *httptest.ResponseRecorder {
	t.Helper()
	return f.postInput(t, user, key, gin.H{"content": content})
}

func (f *lessonFixture) postInput(t *testing.T, user, key string, input gin.H) *httptest.ResponseRecorder {
	t.Helper()
	body, _ := json.Marshal(input)
	request := httptest.NewRequest("POST", "/chat", strings.NewReader(string(body)))
	request.Header.Set("Idempotency-Key", key)
	request.Header.Set("X-Test-User", user)
	response := httptest.NewRecorder()
	f.router.ServeHTTP(response, request)
	return response
}

func TestSelectedStageSurvivesRetryAndScopesSearch(t *testing.T) {
	f := newLessonFixture(t)
	_, err := f.db.Exec(`INSERT INTO learning_goals(id,user_id,client_request_id,input) VALUES('other-goal','owner','other-key','学 Python');
	INSERT INTO learning_steps(id,goal_id,position,title,description)
	VALUES('s2','goal',2,'Select','练习 Select'),('foreign','other-goal',1,'变量','使用变量');
	INSERT INTO learning_records(step_id,xp_awarded) VALUES('s2',10)`)
	if err != nil {
		t.Fatal(err)
	}
	const question = "这个概念是什么？"
	post := func(key, step string) *httptest.ResponseRecorder {
		return f.postInput(t, "owner", key, gin.H{"content": question, "step_id": step})
	}
	if r := post("wrong", "foreign"); r.Code != 404 {
		t.Fatalf("cross-goal stage: %d %s", r.Code, r.Body.String())
	}
	f.teacher.fail = true
	if r := post("review", "s2"); !strings.Contains(r.Body.String(), "event: error") {
		t.Fatal(r.Body.String())
	}
	if r := post("review", "s1"); r.Code != 409 {
		t.Fatalf("changed stage: %d %s", r.Code, r.Body.String())
	}
	f.teacher.fail = false
	if r := f.post(t, "owner", "review", question); !strings.Contains(r.Body.String(), "event: done") {
		t.Fatal(r.Body.String())
	}
	var prompt struct{ Lesson repository.Lesson }
	if err := json.Unmarshal([]byte(f.teacher.lastPrompt[1].Content), &prompt); err != nil {
		t.Fatal(err)
	}
	if prompt.Lesson.Stage != "Select" || prompt.Lesson.Task != "练习 Select" || f.teacher.lastSearch != "Select "+question {
		t.Fatalf("wrong retry context: %+v %q", prompt.Lesson, f.teacher.lastSearch)
	}
	messages, err := repository.ChatHistory(t.Context(), f.db, "owner", "chat")
	if err != nil || len(messages) != 2 || messages[0].StepID != "s2" || messages[1].StepID != "s2" {
		t.Fatalf("history: %+v %v", messages, err)
	}
	if r := post("review", "s2"); !strings.Contains(r.Body.String(), "event: done") || f.teacher.calls != 2 {
		t.Fatalf("replay: %s", r.Body.String())
	}
}

func TestFailedReplyResumesSamePairAndReplaysSources(t *testing.T) {
	f := newLessonFixture(t)
	ctx := t.Context()
	f.teacher.fail = true
	response := f.post(t, "owner", "first", "Channel 是什么？")
	for _, frame := range []string{"event: meta", "event: sources", "event: delta", "event: error", "model_unavailable"} {
		if !strings.Contains(response.Body.String(), frame) {
			t.Fatalf("missing %s in %s", frame, response.Body.String())
		}
	}
	messages, err := repository.ChatHistory(ctx, f.db, "owner", "chat")
	if err != nil || len(messages) != 2 {
		t.Fatalf("history: %v %v", messages, err)
	}
	failed := messages[1]
	if failed.Status != "failed" || failed.Content != "先来看一个例子。" || len(failed.Sources) != 1 {
		t.Fatalf("incomplete draft: %+v", failed)
	}
	f.teacher.fail = false
	response = f.post(t, "owner", "first", "Channel 是什么？")
	if !strings.Contains(response.Body.String(), "event: done") {
		t.Fatal(response.Body.String())
	}
	messages, err = repository.ChatHistory(ctx, f.db, "owner", "chat")
	if err != nil || len(messages) != 2 || messages[1].ID != failed.ID || messages[1].Status != "completed" || len(messages[1].Sources) != 1 {
		t.Fatalf("retry: %v %v", messages, err)
	}
	reply := messages[1]
	replay := f.post(t, "owner", "first", "Channel 是什么？")
	if !strings.Contains(replay.Body.String(), reply.Sources[0].ID) || f.teacher.searches != 2 || f.teacher.calls != 2 {
		t.Fatalf("replay: %s", replay.Body.String())
	}
	if got := f.post(t, "owner", "first", "另一份输入").Code; got != 409 {
		t.Fatalf("conflict %d", got)
	}
	if got := f.post(t, "other", "private", "我想学并发").Code; got != 404 {
		t.Fatalf("ownership %d", got)
	}
	if _, err = repository.ChatHistory(ctx, f.db, "other", "chat"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
}

func TestPendingReplyRecoveryAndExplicitMemory(t *testing.T) {
	f := newLessonFixture(t)
	ctx := t.Context()
	const preference = "我喜欢先看例子"
	pending, err := repository.StartReply(ctx, f.db, "owner", "chat", "pref", preference, "")
	if err != nil {
		t.Fatal(err)
	}
	if r := f.post(t, "owner", "other", "你好"); r.Code != 409 {
		t.Fatal(r.Body.String())
	}
	if err = repository.RecoverInterrupted(ctx, f.db); err != nil {
		t.Fatal(err)
	}
	answered := f.post(t, "owner", "pref", preference)
	if !strings.Contains(answered.Body.String(), pending.Reply.ID) || !strings.Contains(answered.Body.String(), "event: done") {
		t.Fatal(answered.Body.String())
	}
	memories, err := repository.ListMemories(ctx, f.db, "owner")
	if err != nil || len(memories) != 1 || memories[0].Content != preference {
		t.Fatalf("memories: %v %v", memories, err)
	}
	f.post(t, "owner", "follow", "继续")
	if len(f.teacher.lastPrompt) < 5 || !strings.Contains(f.teacher.lastPrompt[1].Content, preference) {
		t.Fatal("missing teaching context or history")
	}
	if f.teacher.searches != 0 {
		t.Fatalf("unexpected searches %d", f.teacher.searches)
	}
	if err = repository.DeleteMemory(ctx, f.db, "owner", memories[0].ID); err != nil {
		t.Fatal(err)
	}
	f.post(t, "owner", "follow2", "继续")
	for _, turn := range f.teacher.lastPrompt {
		if strings.Contains(turn.Content, preference) {
			t.Fatal("deleted preference leaked into teaching context")
		}
	}
	history, err := repository.ChatHistory(ctx, f.db, "owner", "chat")
	if err != nil || len(history) != 6 || history[0].Content != preference {
		t.Fatalf("transcript after deletion: %v %v", history, err)
	}
	r := f.post(t, "owner", "rest", "我累了，想休息")
	if !strings.Contains(r.Body.String(), "sleepy") || !strings.Contains(r.Body.String(), "event: done") || f.teacher.calls != 3 {
		t.Fatal(r.Body.String())
	}
}

func TestDeletingPreferenceWhileReplyInFlightDoesNotReviveIt(t *testing.T) {
	f := newLessonFixture(t)
	ctx := t.Context()
	const preference = "我喜欢先举例"
	f.post(t, "owner", "first", preference)
	memories, err := repository.ListMemories(ctx, f.db, "owner")
	if err != nil || len(memories) != 1 {
		t.Fatalf("missing preference: %v %v", memories, err)
	}
	round, err := repository.StartReply(ctx, f.db, "owner", "chat", "again", preference, "")
	if err != nil {
		t.Fatal(err)
	}
	if err = repository.DeleteMemory(ctx, f.db, "owner", memories[0].ID); err != nil {
		t.Fatal(err)
	}
	round.Reply.State = "idle"
	round.Reply.Status = "completed"
	round.Reply.Content = "记住了"
	if err = repository.FinishReply(ctx, f.db, "owner", round.Reply, learningMemory(preference, "Channel")); err != nil {
		t.Fatal(err)
	}
	memories, err = repository.ListMemories(ctx, f.db, "owner")
	if err != nil || len(memories) != 0 {
		t.Fatalf("late reply restored memory: %v %v", memories, err)
	}
}

func TestRestRequiresAffirmativeRequest(t *testing.T) {
	for _, input := range []string{"我不想休息，请继续讲", "不用休息", "先不休息，继续学习"} {
		if wantsRest(input) {
			t.Fatalf("negative rest request triggered a break: %q", input)
		}
	}
	for _, input := range []string{"我想休息一下", "我累了，今天先到这里"} {
		if !wantsRest(input) {
			t.Fatalf("explicit rest request was missed: %q", input)
		}
	}
}
