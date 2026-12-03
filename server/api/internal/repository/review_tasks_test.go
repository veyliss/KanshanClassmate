package repository

import (
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func reviewTaskFixture(t *testing.T) (*sql.DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "reviews.db")
	db, err := OpenSQLite(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	_, err = db.ExecContext(t.Context(), `INSERT INTO users(id,session_token_hash) VALUES('learner',randomblob(32)),('other',randomblob(32));
	INSERT INTO learning_goals(id,user_id,client_request_id,input) VALUES
	('goal-a','learner','a','学习 Go'),('goal-b','learner','b','另一个目标'),('foreign-goal','other','foreign','别人的目标');
	INSERT INTO learning_steps(id,goal_id,position,title,description) VALUES
	('step-a','goal-a',1,'同名阶段','任务 A'),('step-a2','goal-a',2,'其它阶段','任务 A2'),
	('step-b','goal-b',1,'同名阶段','任务 B'),('foreign-step','foreign-goal',1,'同名阶段','别人的任务');
	INSERT INTO conversations(id,user_id,goal_id) VALUES
	('chat-a','learner','goal-a'),('chat-b','learner','goal-b'),('foreign-chat','other','foreign-goal');
	INSERT INTO learning_records(step_id,xp_awarded) VALUES('step-a',10);`)
	if err != nil {
		t.Fatal(err)
	}
	return db, path
}

func finishReviewDifficulty(t *testing.T, db *sql.DB, user, conversation, step, key, focus string) ReviewTask {
	t.Helper()
	ctx := t.Context()
	var title string
	if err := db.QueryRowContext(ctx, "SELECT title FROM learning_steps WHERE id=?", step).Scan(&title); err != nil {
		t.Fatal(err)
	}
	round, err := StartReply(ctx, db, user, conversation, key, focus, step)
	if err != nil {
		t.Fatal(err)
	}
	round.Reply.Status, round.Reply.State, round.Reply.Content = "completed", "idle", "一起重新理解这个概念。"
	// The transient reply and memory key must not override the persisted stage.
	round.Reply.StepID = "untrusted-stage"
	memory := &ChatMemory{Kind: "learning", Key: "caller-supplied-key", Content: "复习「" + title + "」：" + focus}
	if err := FinishReply(ctx, db, user, round.Reply, memory); err != nil {
		t.Fatal(err)
	}
	var id string
	if err := db.QueryRowContext(ctx, "SELECT id FROM memories WHERE user_id=? AND kind='learning' AND key=?", user, "review-step:"+step).Scan(&id); err != nil {
		t.Fatal(err)
	}
	task, err := ReadReviewTask(ctx, db, user, id)
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func TestReviewTasksKeepStableStageIdentityResultsAndReopen(t *testing.T) {
	db, path := reviewTaskFixture(t)
	ctx := t.Context()
	before, err := ReadHome(ctx, db, "learner")
	if err != nil {
		t.Fatal(err)
	}
	a := finishReviewDifficulty(t, db, "learner", "chat-a", "step-a", "a-one", "我不明白第一个目标的例子")
	b := finishReviewDifficulty(t, db, "learner", "chat-b", "step-b", "b-one", "我不明白第二个目标的例子")
	if a.ID == b.ID || a.GoalID != "goal-a" || b.GoalID != "goal-b" || a.StepID != "step-a" || b.StepID != "step-b" || a.StepTitle != b.StepTitle {
		t.Fatalf("same-name stages were conflated: a=%+v b=%+v", a, b)
	}
	if a.Focus != "我不明白第一个目标的例子" || a.Status != "pending" || a.Revision != 1 || a.ReviewedAt != nil {
		t.Fatalf("new difficulty: %+v", a)
	}
	var raw string
	if err := db.QueryRowContext(ctx, "SELECT content FROM memories WHERE id=?", a.ID).Scan(&raw); err != nil || raw != "复习「同名阶段」："+a.Focus {
		t.Fatalf("memory content was changed: %q %v", raw, err)
	}
	mastered, err := SetReviewResult(ctx, db, "learner", a.ID, "mastered", 1)
	if err != nil || mastered.Status != "mastered" || mastered.Revision != 2 || mastered.ReviewedAt == nil {
		t.Fatalf("mastery result: %+v %v", mastered, err)
	}
	if _, err := time.Parse(time.RFC3339, *mastered.ReviewedAt); err != nil {
		t.Fatal(err)
	}
	// Model a later retry without sleeping: rewriting the timestamp to now would
	// be observable even when the test's requests otherwise share one second.
	if _, err := db.ExecContext(ctx, "UPDATE review_tasks SET reviewed_at='2001-02-03 04:05:06' WHERE memory_id=?", a.ID); err != nil {
		t.Fatal(err)
	}
	mastered, err = ReadReviewTask(ctx, db, "learner", a.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, revision := range []int{1, 2} {
		repeated, err := SetReviewResult(ctx, db, "learner", a.ID, "mastered", revision)
		if err != nil || !reflect.DeepEqual(mastered, repeated) {
			t.Fatalf("same result changed timestamp or revision: %+v %v", repeated, err)
		}
	}
	tasks, err := ListReviewTasks(ctx, db, "learner")
	if err != nil || len(tasks) != 2 || tasks[0].ID != b.ID || tasks[1].ID != a.ID {
		t.Fatalf("mastered task was not listed after open work: %+v %v", tasks, err)
	}
	if _, err := SetReviewResult(ctx, db, "learner", a.ID, "needs_practice", 1); !errors.Is(err, ErrReviewConflict) {
		t.Fatalf("stale different result was accepted: %v", err)
	}
	practice, err := SetReviewResult(ctx, db, "learner", a.ID, "needs_practice", 2)
	if err != nil || practice.Status != "needs_practice" || practice.Revision != 3 || practice.ReviewedAt == nil || *practice.ReviewedAt == *mastered.ReviewedAt {
		t.Fatalf("practice result: %+v %v", practice, err)
	}
	for _, revision := range []int{0, 1, 4} {
		if _, err := SetReviewResult(ctx, db, "learner", a.ID, "needs_practice", revision); !errors.Is(err, ErrReviewConflict) {
			t.Fatalf("unrelated revision %d was accepted: %v", revision, err)
		}
	}
	if _, err := db.ExecContext(ctx, "UPDATE learning_steps SET title='新阶段标题' WHERE id='step-a'"); err != nil {
		t.Fatal(err)
	}
	reset := finishReviewDifficulty(t, db, "learner", "chat-a", "step-a", "a-two", "我还是不明白更新后的例子")
	if reset.ID != a.ID || reset.Revision != 4 || reset.Status != "pending" || reset.ReviewedAt != nil || reset.StepTitle != "新阶段标题" || reset.Focus != "我还是不明白更新后的例子" {
		t.Fatalf("new difficulty did not reset the same stable task: %+v", reset)
	}
	if _, err := SetReviewResult(ctx, db, "learner", a.ID, "needs_practice", 3); !errors.Is(err, ErrReviewConflict) {
		t.Fatalf("result from before the new difficulty was accepted: %v", err)
	}
	latest := finishReviewDifficulty(t, db, "learner", "chat-a", "step-a", "a-three", reset.Focus)
	if latest.ID != a.ID || latest.Revision != 5 || latest.ReviewedAt != nil {
		t.Fatalf("another new difficulty did not advance the revision: %+v", latest)
	}
	replay, err := StartReply(ctx, db, "learner", "chat-a", "a-three", reset.Focus, "step-a")
	if err != nil || replay.Reply.Status != "completed" || replay.Reply.StepID != "step-a" {
		t.Fatalf("completed chat replay: %+v %v", replay, err)
	}
	unchanged, err := ReadReviewTask(ctx, db, "learner", a.ID)
	if err != nil || !reflect.DeepEqual(latest, unchanged) {
		t.Fatalf("chat replay changed the task: %+v %v", unchanged, err)
	}
	for _, id := range []string{a.ID, "missing"} {
		if _, err := ReadReviewTask(ctx, db, "other", id); !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("foreign read: %v", err)
		}
		if _, err := SetReviewResult(ctx, db, "other", id, "mastered", 5); !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("foreign write: %v", err)
		}
	}
	foreign := finishReviewDifficulty(t, db, "other", "foreign-chat", "foreign-step", "foreign", "我不理解自己的阶段")
	tasks, err = ListReviewTasks(ctx, db, "learner")
	if err != nil || len(tasks) != 2 {
		t.Fatalf("foreign task was listed: %+v %v", tasks, err)
	}
	if _, err := ReadReviewTask(ctx, db, "learner", foreign.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("foreign task is readable: %v", err)
	}
	// The title rename is deliberately outside review behavior; results must not
	// change completion records, XP, or stage completion flags.
	after, err := ReadHome(ctx, db, "learner")
	completionFlags := func(home Home) map[string]bool {
		flags := map[string]bool{}
		for _, goal := range home.Goals {
			for _, step := range goal.Steps {
				flags[step.ID] = step.Completed
			}
		}
		return flags
	}
	if err != nil || before.TotalXP != after.TotalXP || !reflect.DeepEqual(before.RecentRecords, after.RecentRecords) || !reflect.DeepEqual(completionFlags(before), completionFlags(after)) {
		t.Fatalf("review changed learning results: before=%+v after=%+v error=%v", before, after, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenSQLite(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	restored, err := ReadReviewTask(ctx, reopened, "learner", a.ID)
	if err != nil || !reflect.DeepEqual(latest, restored) {
		t.Fatalf("reopen changed the review: %+v %v", restored, err)
	}
}

func TestReviewMemoryDeletionBlocksLateReplyAndKeepsTranscript(t *testing.T) {
	db, _ := reviewTaskFixture(t)
	ctx := t.Context()
	task := finishReviewDifficulty(t, db, "learner", "chat-a", "step-a", "first", "我还不明白")
	if err := DeleteMemory(ctx, db, "other", task.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadReviewTask(ctx, db, "learner", task.ID); err != nil {
		t.Fatalf("foreign memory deletion removed the task: %v", err)
	}
	round, err := StartReply(ctx, db, "learner", "chat-a", "late", "我还是不懂", "step-a")
	if err != nil {
		t.Fatal(err)
	}
	if err := DeleteMemory(ctx, db, "learner", task.ID); err != nil {
		t.Fatal(err)
	}
	round.Reply.Status, round.Reply.State, round.Reply.Content = "completed", "idle", "迟到的讲解"
	if err := FinishReply(ctx, db, "learner", round.Reply, &ChatMemory{Kind: "learning", Content: "复习「同名阶段」：我还是不懂"}); err != nil {
		t.Fatal(err)
	}
	tasks, err := ListReviewTasks(ctx, db, "learner")
	if err != nil || tasks == nil || len(tasks) != 0 {
		t.Fatalf("late reply revived a deleted task: %+v %v", tasks, err)
	}
	memories, err := ListMemories(ctx, db, "learner")
	if err != nil || len(memories) != 0 {
		t.Fatalf("late reply revived deleted memory: %+v %v", memories, err)
	}
	history, err := ChatHistory(ctx, db, "learner", "chat-a")
	if err != nil || len(history) != 4 || history[3].Content != "迟到的讲解" || history[3].Status != "completed" {
		t.Fatalf("deletion lost transcript: %+v %v", history, err)
	}
	restored := finishReviewDifficulty(t, db, "learner", "chat-a", "step-a", "new", "我又遇到了一个新困难")
	if restored.ID == task.ID || restored.Revision != 1 || restored.Status != "pending" {
		t.Fatalf("new post-deletion difficulty: %+v", restored)
	}
	mastered, err := SetReviewResult(ctx, db, "learner", restored.ID, "mastered", 1)
	if err != nil {
		t.Fatal(err)
	}
	failed, err := StartReply(ctx, db, "learner", "chat-a", "failed", "我还是不会", "step-a")
	if err != nil {
		t.Fatal(err)
	}
	failed.Reply.Status, failed.Reply.State = "completed", "idle"
	if err := FinishReply(ctx, db, "other", failed.Reply, &ChatMemory{Kind: "learning", Content: "不应写入"}); err == nil {
		t.Fatal("another user finalized the reply")
	}
	failed.Reply.Status = "failed"
	if err := FinishReply(ctx, db, "learner", failed.Reply, &ChatMemory{Kind: "learning", Content: "不应保存失败轮次的困难"}); err != nil {
		t.Fatal(err)
	}
	unchanged, err := ReadReviewTask(ctx, db, "learner", restored.ID)
	if err != nil || !reflect.DeepEqual(mastered, unchanged) {
		t.Fatalf("failed reply reset the mastered task: %+v %v", unchanged, err)
	}
}

func TestLessonContextOnlyIncludesCurrentUnmasteredReview(t *testing.T) {
	db, _ := reviewTaskFixture(t)
	ctx := t.Context()
	a := finishReviewDifficulty(t, db, "learner", "chat-a", "step-a", "a", "我不明白目标 A")
	b := finishReviewDifficulty(t, db, "learner", "chat-b", "step-b", "b", "我不明白目标 B")
	_, err := db.ExecContext(ctx, `INSERT INTO memories(id,user_id,kind,key,content) VALUES
	('preference','learner','preference','style','先举例再解释'),
	('legacy','learner','learning','review:无法定位','未能唯一绑定的旧学习记忆')`)
	if err != nil {
		t.Fatal(err)
	}
	check := func(conversation, step, key string, include, exclude []string) {
		t.Helper()
		round, err := StartReply(ctx, db, "learner", conversation, key, "继续", step)
		if err != nil {
			t.Fatal(err)
		}
		lesson, _, err := LessonContext(ctx, db, "learner", conversation, key)
		if err != nil {
			t.Fatal(err)
		}
		joined := strings.Join(lesson.Memories, "\n")
		for _, content := range append(include, "先举例再解释", "未能唯一绑定的旧学习记忆") {
			if !strings.Contains(joined, content) {
				t.Fatalf("context omitted %q: %+v", content, lesson)
			}
		}
		for _, content := range exclude {
			if strings.Contains(joined, content) {
				t.Fatalf("context included unrelated/mastered review %q: %+v", content, lesson)
			}
		}
		round.Reply.Status, round.Reply.State = "failed", "idle"
		if err := FinishReply(ctx, db, "learner", round.Reply, nil); err != nil {
			t.Fatal(err)
		}
	}
	check("chat-a", "step-a", "a-pending", []string{a.Focus}, []string{b.Focus})
	check("chat-a", "step-a2", "other-stage", nil, []string{a.Focus, b.Focus})
	if _, err := SetReviewResult(ctx, db, "learner", a.ID, "mastered", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := SetReviewResult(ctx, db, "learner", b.ID, "needs_practice", 1); err != nil {
		t.Fatal(err)
	}
	check("chat-a", "step-a", "a-mastered", nil, []string{a.Focus, b.Focus})
	check("chat-b", "step-b", "b-practice", []string{b.Focus}, []string{a.Focus})
}

func TestConcurrentReviewResultsRejectConflictsAndReplaySameResult(t *testing.T) {
	db, path := reviewTaskFixture(t)
	ctx := t.Context()
	a := finishReviewDifficulty(t, db, "learner", "chat-a", "step-a", "a", "我不明白 A")
	b := finishReviewDifficulty(t, db, "learner", "chat-b", "step-b", "b", "我不明白 B")
	second, err := OpenSQLite(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	type result struct {
		task ReviewTask
		err  error
	}
	results := make(chan result, 8)
	for i, status := range []string{"mastered", "needs_practice"} {
		go func(db *sql.DB, status string) {
			task, err := SetReviewResult(ctx, db, "learner", a.ID, status, 1)
			results <- result{task, err}
		}([]*sql.DB{db, second}[i], status)
	}
	var changed, conflicts int
	for range 2 {
		saved := <-results
		if saved.err == nil && saved.task.Revision == 2 {
			changed++
		} else if errors.Is(saved.err, ErrReviewConflict) {
			conflicts++
		} else {
			t.Fatalf("concurrent different results: %+v %v", saved.task, saved.err)
		}
	}
	if changed != 1 || conflicts != 1 {
		t.Fatalf("lost update: changed=%d conflicts=%d", changed, conflicts)
	}
	for i := range 8 {
		go func(db *sql.DB) {
			task, err := SetReviewResult(ctx, db, "learner", b.ID, "mastered", 1)
			results <- result{task, err}
		}([]*sql.DB{db, second}[i%2])
	}
	var first ReviewTask
	for i := range 8 {
		saved := <-results
		if saved.err != nil || saved.task.Revision != 2 || saved.task.Status != "mastered" {
			t.Fatalf("concurrent same result: %+v %v", saved.task, saved.err)
		}
		if i == 0 {
			first = saved.task
		} else if !reflect.DeepEqual(first, saved.task) {
			t.Fatalf("same-result retry changed state: first=%+v next=%+v", first, saved.task)
		}
	}
}
