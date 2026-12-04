package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"reflect"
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
	searchErr  error
	lastPrompt []provider.Turn
	lastSearch provider.SourceSearchOptions
}

func (p *teachingProbe) SearchSources(_ context.Context, options provider.SourceSearchOptions) ([]provider.Source, error) {
	p.searches++
	p.lastSearch = options
	if p.searchErr != nil {
		return nil, p.searchErr
	}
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

func TestTemporarySearchFailureKeepsOrdinaryTeachingAndMarksHistory(t *testing.T) {
	for _, code := range []string{"zhihu_rate_limited", "zhihu_quota_exhausted", "zhihu_unavailable"} {
		t.Run(code, func(t *testing.T) {
			f := newLessonFixture(t)
			f.teacher.searchErr = &provider.Error{Code: code, Message: "模拟检索失败"}
			const question = "无缓冲通道为什么会阻塞？"
			stream := f.post(t, "owner", "fallback", question).Body.String()
			if !strings.Contains(stream, `"source_status":"unavailable"`) || !strings.Contains(stream, "event: done") ||
				strings.Contains(stream, "event: error") || f.teacher.calls != 1 || f.teacher.searches != 1 {
				t.Fatal(stream)
			}
			if !strings.Contains(f.teacher.lastPrompt[0].Content, "本轮知乎参考资料暂不可用") ||
				!strings.Contains(f.teacher.lastPrompt[1].Content, `"sources":[]`) {
				t.Fatal(f.teacher.lastPrompt)
			}
			history, err := repository.ChatHistory(t.Context(), f.db, "owner", "chat")
			if err != nil || len(history) != 2 || history[1].SourceStatus != "unavailable" || len(history[1].Sources) != 0 {
				t.Fatalf("history: %+v, %v", history, err)
			}
			replay := f.post(t, "owner", "fallback", question).Body.String()
			if !strings.Contains(replay, `"source_status":"unavailable"`) || f.teacher.calls != 1 || f.teacher.searches != 1 {
				t.Fatal(replay)
			}
			strict := f.post(t, "owner", "strict", "只查知乎，帮我找无缓冲 Channel 的原文。").Body.String()
			if !strings.Contains(strict, `"code":"`+code+`"`) || strings.Contains(strict, "event: done") ||
				f.teacher.calls != 1 || f.teacher.searches != 2 || !f.teacher.lastSearch.ZhihuOnly {
				t.Fatal(strict)
			}
		})
	}
}

func TestExclusiveZhihuEvidenceCanRetryWithinItsScope(t *testing.T) {
	for _, input := range []string{
		"只能引用知乎资料回答：无缓冲 Channel 为什么会阻塞？",
		"请仅参考「知乎」资料讲解 Channel。",
		"只基于知乎资料解释 Channel。",
	} {
		t.Run(input, func(t *testing.T) {
			f := newLessonFixture(t)
			f.teacher.searchErr = &provider.Error{Code: "zhihu_rate_limited", Message: "模拟检索限流"}
			stream := f.post(t, "owner", "strict", input).Body.String()
			if !strings.Contains(stream, `"code":"zhihu_rate_limited"`) || strings.Contains(stream, "event: done") ||
				f.teacher.calls != 0 || f.teacher.searches != 1 || !f.teacher.lastSearch.ZhihuOnly || f.teacher.lastSearch.IncludeWeb {
				t.Fatalf("strict lookup: %+v, stream: %s", f.teacher.lastSearch, stream)
			}

			f.teacher.searchErr = nil
			retry := f.post(t, "owner", "strict", input).Body.String()
			if !strings.Contains(retry, "event: done") || f.teacher.calls != 1 || f.teacher.searches != 2 ||
				!f.teacher.lastSearch.ZhihuOnly || f.teacher.lastSearch.IncludeWeb {
				t.Fatalf("strict retry: %+v, stream: %s", f.teacher.lastSearch, retry)
			}
		})
	}
	if intent := lessonSourceIntent("「只能引用知乎资料」这句话是什么意思？"); intent.zhihuOnly || intent.explicit {
		t.Fatalf("quoted example treated as a request: %+v", intent)
	}
}

func TestOfficialDocumentQueriesNormalizeSpacingAndPunctuation(t *testing.T) {
	for _, input := range []string{
		"请找 CSS position: sticky 的官方文档。",
		"请找CSS position: sticky的官方文档。",
		"请查CSS  position：sticky的官方文档。",
		"请找「CSS position:sticky」的官方文档。",
		"请找　CSS　position:sticky 的官方文档。",
	} {
		intent := lessonSourceIntent(input)
		if query := lessonSearchQuery(repository.Lesson{}, input); query != "CSS position: sticky" || !intent.official {
			t.Errorf("%q: query=%q, intent=%+v", input, query, intent)
		}
	}
	if query := lessonSearchQuery(repository.Lesson{}, "搜索算法如何降低时间复杂度？"); !strings.HasPrefix(query, "搜索算法") {
		t.Errorf("topic lost its prefix: %q", query)
	}
	for _, identifier := range []string{"2001:db8::1", "2001:db8::", "00:11:22:33:44:55", "sha256:ef31"} {
		for _, input := range []string{"请找 " + identifier + " 的官方文档。", "请找 " + identifier + "。"} {
			if query := lessonSearchQuery(repository.Lesson{}, input); query != identifier {
				t.Errorf("%q: query=%q, want %q", input, query, identifier)
			}
		}
	}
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
	if prompt.Lesson.Stage != "Select" || prompt.Lesson.Task != "练习 Select" ||
		f.teacher.lastSearch.Query != "Select" || f.teacher.lastSearch.KnowledgeTopic != "学 Go 并发 Select" {
		t.Fatalf("wrong retry context: %+v %+v", prompt.Lesson, f.teacher.lastSearch)
	}
	messages, err := repository.ChatHistory(t.Context(), f.db, "owner", "chat")
	if err != nil || len(messages) != 2 || messages[0].StepID != "s2" || messages[1].StepID != "s2" {
		t.Fatalf("history: %+v %v", messages, err)
	}
	if r := post("review", "s2"); !strings.Contains(r.Body.String(), "event: done") || f.teacher.calls != 2 {
		t.Fatalf("replay: %s", r.Body.String())
	}
}

func TestExplicitSourceRequestsUseFocusedQueries(t *testing.T) {
	for _, tc := range []struct {
		name, input, state string
		search             provider.SourceSearchOptions
	}{
		{
			name:  "stuck and asks for Zhihu original",
			input: "我卡住了，请帮我找关于 Go 无缓冲 Channel 发送阻塞的知乎原文。", state: "encouraging",
			search: provider.SourceSearchOptions{Query: "Go 无缓冲 Channel 发送阻塞", ZhihuOnly: true},
		},
		{
			name:  "preference and official docs",
			input: "我喜欢先看图解，可以查一下 sync.Mutex 官方文档吗？", state: "curious",
			search: provider.SourceSearchOptions{Query: "sync.Mutex", IncludeWeb: true, PreferOfficial: true},
		},
		{
			name:  "requests search on Zhihu",
			input: "帮我在知乎搜 Go 并发文章。", state: "curious",
			search: provider.SourceSearchOptions{Query: "Go 并发", ZhihuOnly: true},
		},
		{
			name:  "limits search by declining external sites",
			input: "帮我在知乎搜 Go 并发文章，不要搜索其他网站。", state: "curious",
			search: provider.SourceSearchOptions{Query: "Go 并发", ZhihuOnly: true},
		},
		{
			name:  "tired but asks to search the web",
			input: "我累了，但请帮我全网搜索 Go 并发资料。", state: "curious",
			search: provider.SourceSearchOptions{Query: "Go 并发", IncludeWeb: true},
		},
		{
			name:  "explicitly declines search",
			input: "不用搜索，请解释 Go Channel 是什么？", state: "idle",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newLessonFixture(t)
			r := f.post(t, "owner", "sources", tc.input)
			stream := r.Body.String()
			wantSearch := tc.search.Query != ""
			if wantSearch {
				tc.search.KnowledgeTopic = "学 Go 并发 Channel"
				tc.search.RankByRelevance = true
			}
			if !strings.Contains(stream, "event: done") || !strings.Contains(stream, `"companion_state":"`+tc.state+`"`) ||
				strings.Contains(stream, "event: sources") != wantSearch || f.teacher.lastSearch != tc.search {
				t.Fatalf("search: %+v, want %+v; stream: %s", f.teacher.lastSearch, tc.search, stream)
			}
			if prompt := f.teacher.lastPrompt; len(prompt) == 0 || prompt[len(prompt)-1].Content != tc.input {
				t.Fatalf("teaching did not receive original input: %+v", prompt)
			}
		})
	}
	intent := lessonSourceIntent("请找 Go 并发的官方文档，只看知乎原文。")
	if !intent.explicit || !intent.zhihuOnly || intent.includeWeb {
		t.Fatalf("explicit Zhihu constraint did not take priority: %+v", intent)
	}
}

func TestSourceQueryUsesOnePriorQuestionForShortFollowUp(t *testing.T) {
	f := newLessonFixture(t)
	for _, turn := range []struct{ key, input string }{
		{"old", "如何使用 WaitGroup？"},
		{"recent", "如何使用 context.WithCancel？"},
		{"preference", "我喜欢先看图解。"},
		{"followup", "这部分有没有原文链接？"},
	} {
		if r := f.post(t, "owner", turn.key, turn.input); !strings.Contains(r.Body.String(), "event: done") {
			t.Fatal(r.Body.String())
		}
	}
	query := f.teacher.lastSearch.Query
	if query != "使用 context.WithCancel" {
		t.Fatalf("wrong follow-up search context: %q", query)
	}
}

func TestSourceQueryInBranchUsesTheBranchQuestionAndLocalHistory(t *testing.T) {
	f := newLessonFixture(t)
	root := "s1"
	branch, err := repository.CreateBranch(t.Context(), f.db, "owner", "goal", root, "python-branch", "Python 生成器的 close 和 finally 怎么配合？", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct{ key, node, question string }{
		{"root", root, "Go Channel 如何避免重复关闭？"},
		{"branch", branch.ID, "Python 生成器 close 和 finally 执行顺序？"},
		{"followup", branch.ID, "那它什么时候执行"},
	} {
		reply := f.postInput(t, "owner", item.key, gin.H{"content": item.question, "step_id": item.node})
		if !strings.Contains(reply.Body.String(), "event: done") {
			t.Fatal(reply.Body.String())
		}
	}
	if got := f.teacher.lastSearch.Query; got != "Python 生成器 close 和 finally 执行顺序" {
		t.Fatalf("wrong branch search context: %q", got)
	}
}

func TestFollowUpUsesSelectedReplyOutsideRecentHistory(t *testing.T) {
	f := newLessonFixture(t)
	ctx := t.Context()
	_, err := f.db.Exec(`INSERT INTO learning_steps(id,goal_id,position,title,description) VALUES('s2','goal',2,'Select','练习 Select');
		INSERT INTO learning_goals(id,user_id,client_request_id,input) VALUES('another-goal','owner','another-key','学 Rust');
		INSERT INTO conversations(id,user_id,goal_id) VALUES('another-chat','owner','another-goal');
		INSERT INTO messages(id,conversation_id,request_id,role,content,status)
			VALUES('another-reply','another-chat','another-turn','assistant','另一个目标的回复','completed');`)
	if err != nil {
		t.Fatal(err)
	}
	first, err := repository.StartReply(ctx, f.db, "owner", "chat", "earlier", "Go Channel 发送阻塞的条件是什么？", "s1")
	if err != nil {
		t.Fatal(err)
	}
	const selected = "原阶段独有的推导。\n先休息一下。\n我希望你用图解讲解。"
	first.Reply.Content = selected
	first.Reply.Status = "completed"
	first.Reply.State = "idle"
	if err := repository.FinishReply(ctx, f.db, "owner", first.Reply, nil); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"recent-1", "recent-2", "recent-3", "recent-4", "recent-5", "recent-6"} {
		r := f.postInput(t, "owner", key, gin.H{"content": "第二阶段的讨论", "step_id": "s2"})
		if !strings.Contains(r.Body.String(), "event: done") {
			t.Fatal(r.Body.String())
		}
	}

	const question = "请把引用的回复画成图解。"
	for _, invalid := range []string{first.UserMessageID, "another-reply"} {
		if r := f.postInput(t, "owner", "followup", gin.H{"content": question, "reply_to_id": invalid}); r.Code != 404 {
			t.Fatalf("accepted invalid reference: %d %s", r.Code, r.Body.String())
		}
	}
	f.teacher.fail = true
	input := gin.H{"content": question, "step_id": "s1", "reply_to_id": first.Reply.ID}
	if r := f.postInput(t, "owner", "followup", input); !strings.Contains(r.Body.String(), "event: error") {
		t.Fatal(r.Body.String())
	}
	var prompt struct{ Lesson repository.Lesson }
	if err := json.Unmarshal([]byte(f.teacher.lastPrompt[1].Content), &prompt); err != nil {
		t.Fatal(err)
	}
	turns := f.teacher.lastPrompt
	if prompt.Lesson.SelectedReply != selected || prompt.Lesson.Stage != "Channel" || turns[len(turns)-1].Content != question {
		t.Fatalf("wrong follow-up context: %+v, last turn %+v", prompt.Lesson, turns[len(turns)-1])
	}
	for _, turn := range turns[2 : len(turns)-1] {
		if strings.Contains(turn.Content, "原阶段独有的推导") {
			t.Fatal("selected reply still appeared in ordinary recent history")
		}
	}
	messages, err := repository.ChatHistory(ctx, f.db, "owner", "chat")
	if err != nil {
		t.Fatal(err)
	}
	failed := messages[len(messages)-1]
	user := messages[len(messages)-2]
	if user.Content != question || user.ReplyToID != first.Reply.ID || failed.Status != "failed" {
		t.Fatalf("reference was not saved with the failed turn: %+v, %+v", user, failed)
	}
	if r := f.post(t, "owner", "followup", question); r.Code != 409 {
		t.Fatalf("changed reference did not conflict: %d %s", r.Code, r.Body.String())
	}
	f.teacher.fail = false
	if r := f.postInput(t, "owner", "followup", input); !strings.Contains(r.Body.String(), "event: done") {
		t.Fatal(r.Body.String())
	}
	retried, err := repository.ChatHistory(ctx, f.db, "owner", "chat")
	if err != nil || len(retried) != len(messages) || retried[len(retried)-1].ID != failed.ID || retried[len(retried)-1].Status != "completed" {
		t.Fatalf("retry changed the turn: %+v %v", retried, err)
	}
	sourceRequest := f.postInput(t, "owner", "find-reference", gin.H{
		"content": "上面这段的官方文档呢？", "step_id": "s1", "reply_to_id": first.Reply.ID,
	})
	if !strings.Contains(sourceRequest.Body.String(), "event: done") ||
		f.teacher.lastSearch.Query != "Go Channel 发送阻塞的条件" || !f.teacher.lastSearch.PreferOfficial {
		t.Fatalf("wrong search context for selected reply: %+v", f.teacher.lastSearch)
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
	for _, test := range []struct {
		name, input string
		rest        bool
	}{
		{"tired but continuing", "我累了，但我还想继续学习，请继续解释 Channel", false},
		{"continuing without punctuation", "我累了但我还想继续学习", false},
		{"tired with teaching request", "今天有点累，请解释 Channel 的同步机制", false},
		{"rest before future search", "我想休息一下，明天再找 Go 官方文档", true},
		{"still wants to learn", "我有点累，不过我还想学 Go", false},
		{"negative rest request", "我不想休息，请继续讲", false},
		{"no need to rest", "不用休息", false},
		{"not yet", "先不休息，继续学习", false},
		{"tired but not resting", "我累了，也不想休息", false},
		{"does not need a break", "我累了，不需要休息", false},
		{"declines a suggested break", "我有点累，但别让我休息", false},
		{"quoted example", "“我累了，想休息”这句话用英语怎么说？", false},
		{"reported quote", "同学说「我累了，想休息」，该怎么回答？", false},
		{"reported speech", "老师说他想休息，我想知道 Channel 为什么会阻塞", false},
		{"quoted refusal is not current intent", "例句是\"不想休息，继续学习\"。我想休息一下", true},
		{"tired on its own", "我累了", true},
		{"sleepy on its own", "我困了", true},
		{"direct rest", "我想休息一下", true},
		{"casual break", "先歇一会儿吧", true},
		{"stop for today", "我累了，今天先到这里", true},
		{"resume tomorrow", "我想休息一下，明天继续学习", true},
		{"resume next time", "今天先学到这里，下次继续讲 Channel", true},
		{"changes mind to rest", "我还想继续学，但我现在想休息一下", true},
		{"changes mind to continue", "我刚才想休息，不过现在继续讲吧", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := wantsRest(test.input); got != test.rest {
				t.Fatalf("wantsRest(%q) = %v, want %v", test.input, got, test.rest)
			}
		})
	}
}

func TestRestIntentRoutesTeachingAndPreservesProgress(t *testing.T) {
	for _, test := range []struct {
		name, input string
		rest        bool
	}{
		{"explicit continuation", "我累了，但我还想继续学习，请继续解释 Channel", false},
		{"continuation without punctuation", "我累了但我还想继续学习", false},
		{"teaching request", "今天有点累，请解释 Channel 的同步机制", false},
		{"negated rest", "我累了，不过先不休息，请继续讲解 Channel", false},
		{"no break needed", "我累了，不需要休息", false},
		{"reported example", "同学说「我累了，想休息」，该怎么回答？", false},
		{"plain reported speech", "老师说他想休息，请解释 Channel 是什么", false},
		{"tired companion response", "我累了", true},
		{"explicit rest", "我想休息一下", true},
		{"casual rest", "先歇一会儿吧", true},
		{"rest before tomorrow", "今天先学到这里，明天继续学习", true},
		{"rest before future search", "我想休息一下，明天再找 Go 官方文档", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newLessonFixture(t)
			ctx := t.Context()
			_, err := f.db.ExecContext(ctx, `INSERT INTO learning_steps(id,goal_id,position,title,description)
				VALUES('s2','goal',2,'Select','练习 Select'),('s3','goal',3,'实践','完成练习')`)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = repository.CompleteStep(ctx, f.db, "owner", "goal", "s3"); err != nil {
				t.Fatal(err)
			}
			before, err := repository.ReadHome(ctx, f.db, "owner")
			if err != nil {
				t.Fatal(err)
			}

			response := f.post(t, "owner", "intent", test.input)
			if response.Code != 200 || !strings.Contains(response.Body.String(), "event: done") || strings.Contains(response.Body.String(), "event: error") {
				t.Fatalf("reply: %d %s", response.Code, response.Body.String())
			}
			history, err := repository.ChatHistory(ctx, f.db, "owner", "chat")
			if err != nil || len(history) != 2 {
				t.Fatalf("history: %+v %v", history, err)
			}
			if history[0].Content != test.input || history[0].StepID != "s1" || history[1].StepID != "s1" || history[1].Status != "completed" {
				t.Fatalf("saved turn: %+v", history)
			}
			if test.rest {
				if f.teacher.calls != 0 || f.teacher.searches != 0 || history[1].State != "sleepy" || !strings.Contains(history[1].Content, "今天就学到这里吧") || len(history[1].Sources) != 0 {
					t.Fatalf("rest did not bypass upstreams: calls=%d searches=%d reply=%+v", f.teacher.calls, f.teacher.searches, history[1])
				}
			} else {
				if f.teacher.calls != 1 || f.teacher.searches != 1 || history[1].State == "sleepy" || len(history[1].Sources) != 1 {
					t.Fatalf("teaching was skipped: calls=%d searches=%d reply=%+v", f.teacher.calls, f.teacher.searches, history[1])
				}
				if !strings.Contains(f.teacher.lastSearch.Query, "Channel") || f.teacher.lastPrompt[len(f.teacher.lastPrompt)-1].Content != test.input {
					t.Fatalf("changed teaching request: search=%+v prompt=%+v", f.teacher.lastSearch, f.teacher.lastPrompt)
				}
			}

			after, err := repository.ReadHome(ctx, f.db, "owner")
			if err != nil || !reflect.DeepEqual(before, after) {
				t.Fatalf("intent changed learning progress: before=%+v after=%+v error=%v", before, after, err)
			}
		})
	}
}
