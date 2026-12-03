package repository

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"kanshan.local/api/internal/provider"
)

func pathFixture(t *testing.T, count int) (*sql.DB, string, Goal) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "paths.db")
	db, err := OpenSQLite(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.ExecContext(t.Context(), "INSERT INTO users(id,session_token_hash) VALUES('learner',randomblob(32)),('other',randomblob(32))"); err != nil {
		t.Fatal(err)
	}
	steps := []Step{}
	for i := range count {
		steps = append(steps, Step{Title: fmt.Sprintf("原阶段%d", i+1), Description: "原学习任务"})
	}
	goal, err := CreateGoal(t.Context(), db, "learner", "goal", "学习 Go 并发", steps)
	if err != nil {
		t.Fatal(err)
	}
	return db, path, *goal
}

func pathDraft(count int) []PathDraftStep {
	steps := []PathDraftStep{}
	for i := range count {
		steps = append(steps, PathDraftStep{Title: fmt.Sprintf("调整阶段%d", i+1), Description: "用小练习检查理解"})
	}
	return steps
}

func pathStepIDs(steps []Step) []string {
	ids := []string{}
	for _, step := range steps {
		ids = append(ids, step.ID)
	}
	return ids
}

func pathPreview(t *testing.T, db *sql.DB, goalID string, version, count int) PathAdjustment {
	t.Helper()
	basis, err := ReadPathAdjustmentContext(t.Context(), db, "learner", goalID, version)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := CreatePathAdjustment(t.Context(), db, "learner", basis, "希望多一些实践", "先巩固概念再做小练习", pathDraft(count))
	if err != nil {
		t.Fatal(err)
	}
	return preview
}

func TestPathAdjustmentKeepsHistoryResultsAndCurrentEntryPoints(t *testing.T) {
	db, path, original := pathFixture(t, 5)
	ctx := t.Context()
	kept := []string{original.Steps[1].ID, original.Steps[3].ID}
	var originalCompletion Completion
	for _, id := range kept {
		item, err := CompleteStep(ctx, db, "learner", original.ID, id)
		if err != nil {
			t.Fatal(err)
		}
		if id == kept[0] {
			originalCompletion = item
		}
	}
	retired := original.Steps[0]
	round, err := StartReply(ctx, db, "learner", original.ConversationID, "old-turn", "我不理解原阶段", retired.ID)
	if err != nil {
		t.Fatal(err)
	}
	sources := []provider.Source{{Title: "原文", Excerpt: "原摘要", URL: "https://www.zhihu.com/question/1", Provider: "zhihu"}}
	if err := SaveChatSources(ctx, db, round.Reply.ID, sources); err != nil {
		t.Fatal(err)
	}
	round.Reply.Content, round.Reply.Status, round.Reply.State = "保留的旧阶段讲解", "completed", "idle"
	if err := FinishReply(ctx, db, "learner", round.Reply, &ChatMemory{Kind: "learning", Content: "复习「" + retired.Title + "」：我不理解原阶段"}); err != nil {
		t.Fatal(err)
	}
	card, err := SaveKnowledgeCard(ctx, db, "learner", round.Reply.ID)
	if err != nil {
		t.Fatal(err)
	}
	basis, err := ReadPathAdjustmentContext(ctx, db, "learner", original.ID, 1)
	if err != nil || len(basis.ReviewTasks) != 1 || basis.ReviewTasks[0].StepID != retired.ID {
		t.Fatalf("adjustment context: %+v %v", basis, err)
	}
	reviewID := basis.ReviewTasks[0].ID
	before, err := ReadHome(ctx, db, "learner")
	if err != nil {
		t.Fatal(err)
	}
	preview := pathPreview(t, db, original.ID, 1, 2)
	otherPreview := pathPreview(t, db, original.ID, 1, 2)
	if preview.BaseVersion != 1 || !reflect.DeepEqual(pathStepIDs(preview.KeptSteps), kept) || len(preview.ReplacementSteps) != 2 {
		t.Fatalf("preview changed completed stages: %+v", preview)
	}
	unchanged, err := ReadHome(ctx, db, "learner")
	if err != nil || !reflect.DeepEqual(before, unchanged) {
		t.Fatalf("preview changed active path: before=%+v after=%+v error=%v", before, unchanged, err)
	}
	version, err := ConfirmPathAdjustment(ctx, db, "learner", original.ID, preview.ID)
	if err != nil || version != 2 {
		t.Fatalf("confirmation: %d %v", version, err)
	}
	home, err := ReadHome(ctx, db, "learner")
	if err != nil {
		t.Fatal(err)
	}
	current := home.Goals[0]
	if current.PathVersion != 2 || current.ConversationID != original.ConversationID || len(current.Steps) != 4 || home.TotalXP != 20 || !reflect.DeepEqual(pathStepIDs(current.Steps[:2]), kept) {
		t.Fatalf("confirmed path lost identity, order or XP: %+v", home)
	}
	for _, step := range current.Steps[2:] {
		for _, old := range original.Steps {
			if step.ID == old.ID {
				t.Fatalf("replacement reused an old pending stage: %+v", step)
			}
		}
	}
	if home.CurrentStepID == nil || *home.CurrentStepID != current.Steps[2].ID {
		t.Fatalf("first replacement is not current: %+v", home)
	}
	if _, err := CompleteStep(ctx, db, "learner", original.ID, retired.ID); !errors.Is(err, ErrPathChanged) {
		t.Fatalf("retired unfinished stage awarded XP: %v", err)
	}
	repeatedCompletion, err := CompleteStep(ctx, db, "learner", original.ID, kept[0])
	if err != nil || !reflect.DeepEqual(originalCompletion, repeatedCompletion) {
		t.Fatalf("original completed result changed: %+v %v", repeatedCompletion, err)
	}
	versions, err := ListPathVersions(ctx, db, "learner", original.ID)
	if err != nil || len(versions) != 2 || versions[0].Version != 2 || versions[1].Version != 1 || !reflect.DeepEqual(versions[1].Steps, basis.Goal.Steps) || !reflect.DeepEqual(versions[0].Steps, current.Steps) {
		t.Fatalf("version history: %+v %v", versions, err)
	}
	if versions[0].Reason != preview.Reason || versions[0].Feedback != preview.Feedback || versions[1].Feedback != "" {
		t.Fatalf("version explanation: %+v", versions)
	}
	if _, err := time.Parse(time.RFC3339, versions[0].CreatedAt); err != nil {
		t.Fatal(err)
	}
	summary, err := ReadDailySummary(ctx, db, "learner", time.Now().UTC(), time.UTC)
	if err != nil || summary.NextTask == nil || summary.NextTask.StepID != current.Steps[2].ID || summary.NextTask.StepPosition != 3 || summary.NextTask.StepCount != 4 {
		t.Fatalf("daily summary used an old stage: %+v %v", summary, err)
	}
	greeting, err := ClaimOnlineGreeting(ctx, db, "learner", time.Now())
	if err != nil || greeting.Greeting == nil || greeting.Greeting.StepID == nil || *greeting.Greeting.StepID != current.Steps[2].ID {
		t.Fatalf("greeting used an old stage: %+v %v", greeting, err)
	}
	auto, err := StartReply(ctx, db, "learner", original.ConversationID, "auto", "继续", "")
	if err != nil || auto.Reply.StepID != current.Steps[2].ID {
		t.Fatalf("default chat used an old stage: %+v %v", auto, err)
	}
	auto.Reply.Status, auto.Reply.State = "failed", "idle"
	if err := FinishReply(ctx, db, "learner", auto.Reply, nil); err != nil {
		t.Fatal(err)
	}
	old, err := StartReply(ctx, db, "learner", original.ConversationID, "old-review", "回顾旧阶段", retired.ID)
	if err != nil || old.Reply.StepID != retired.ID {
		t.Fatalf("explicit old stage is not readable: %+v %v", old, err)
	}
	lesson, _, err := LessonContext(ctx, db, "learner", original.ConversationID, "old-review")
	if err != nil || lesson.Stage != retired.Title {
		t.Fatalf("old lesson context: %+v %v", lesson, err)
	}
	old.Reply.Status, old.Reply.State, old.Reply.Content = "completed", "idle", "旧阶段回顾"
	if err := FinishReply(ctx, db, "learner", old.Reply, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadReviewTask(ctx, db, "learner", reviewID); err != nil {
		t.Fatalf("retired review task disappeared: %v", err)
	}
	newBasis, err := ReadPathAdjustmentContext(ctx, db, "learner", original.ID, 2)
	if err != nil || len(newBasis.ReviewTasks) != 0 {
		t.Fatalf("retired review was sent as current adjustment input: %+v %v", newBasis, err)
	}
	if _, err := CompleteStep(ctx, db, "learner", original.ID, current.Steps[2].ID); err != nil {
		t.Fatal(err)
	}
	third := pathPreview(t, db, original.ID, 2, 1)
	if applied, err := ConfirmPathAdjustment(ctx, db, "learner", original.ID, third.ID); err != nil || applied != 3 {
		t.Fatalf("second adjustment: %d %v", applied, err)
	}
	if applied, err := ConfirmPathAdjustment(ctx, db, "learner", original.ID, preview.ID); err != nil || applied != 2 {
		t.Fatalf("old successful preview did not replay its applied version: %d %v", applied, err)
	}
	if _, err := ConfirmPathAdjustment(ctx, db, "learner", original.ID, otherPreview.ID); !errors.Is(err, ErrPathChanged) {
		t.Fatalf("another old preview was accepted: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenSQLite(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	restoredCard, err := ReadKnowledgeCard(ctx, reopened, "learner", card.ID)
	if err != nil || !reflect.DeepEqual(card, restoredCard) {
		t.Fatalf("old message/card/source changed after reopen: %+v %v", restoredCard, err)
	}
	restored, err := ReadHome(ctx, reopened, "learner")
	if err != nil || restored.Goals[0].PathVersion != 3 || restored.TotalXP != 30 {
		t.Fatalf("path or XP changed after reopen: %+v %v", restored, err)
	}
	if _, err := ReadReviewTask(ctx, reopened, "learner", reviewID); err != nil {
		t.Fatalf("old review did not survive reopen: %v", err)
	}
}

func TestPathAdjustmentRejectsStaleUnavailableAndInvalidDrafts(t *testing.T) {
	db, _, goal := pathFixture(t, 3)
	ctx := t.Context()
	basis, err := ReadPathAdjustmentContext(ctx, db, "learner", goal.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	preview := pathPreview(t, db, goal.ID, 1, 3)
	if _, err := ReadPathAdjustmentContext(ctx, db, "other", goal.ID, 1); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("foreign context: %v", err)
	}
	if _, err := CreatePathAdjustment(ctx, db, "other", basis, "反馈", "原因", pathDraft(3)); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("foreign preview: %v", err)
	}
	if _, err := ConfirmPathAdjustment(ctx, db, "other", goal.ID, preview.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("foreign confirmation: %v", err)
	}
	if _, err := ListPathVersions(ctx, db, "other", goal.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("foreign history: %v", err)
	}
	if _, err := ReadPathAdjustmentContext(ctx, db, "learner", goal.ID, 2); !errors.Is(err, ErrPathChanged) {
		t.Fatalf("wrong version: %v", err)
	}
	if _, err := CompleteStep(ctx, db, "learner", goal.ID, goal.Steps[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := CreatePathAdjustment(ctx, db, "learner", basis, "反馈", "原因", pathDraft(3)); !errors.Is(err, ErrPathChanged) {
		t.Fatalf("completion during generation was not detected: %v", err)
	}
	if _, err := ConfirmPathAdjustment(ctx, db, "learner", goal.ID, preview.ID); !errors.Is(err, ErrPathChanged) {
		t.Fatalf("completion after preview was not detected: %v", err)
	}
	fresh, err := ReadPathAdjustmentContext(ctx, db, "learner", goal.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	archivedPreview := pathPreview(t, db, goal.ID, 1, 2)
	if _, err := db.ExecContext(ctx, "UPDATE learning_goals SET status='archived' WHERE id=?", goal.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := CreatePathAdjustment(ctx, db, "learner", fresh, "反馈", "原因", pathDraft(2)); !errors.Is(err, ErrPathAdjustmentUnavailable) {
		t.Fatalf("archived generation: %v", err)
	}
	if _, err := ConfirmPathAdjustment(ctx, db, "learner", goal.ID, archivedPreview.ID); !errors.Is(err, ErrPathAdjustmentUnavailable) {
		t.Fatalf("archived confirmation: %v", err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE learning_goals SET status='active' WHERE id=?", goal.ID); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, feedback, reason string
		steps                  []PathDraftStep
	}{
		{"too few", "反馈", "原因", pathDraft(1)},
		{"too many", "反馈", "原因", pathDraft(5)},
		{"empty", "反馈", "原因", nil},
		{"empty title", "反馈", "原因", []PathDraftStep{{Title: " ", Description: "任务"}, {Title: "标题", Description: "任务"}}},
		{"long title", "反馈", "原因", []PathDraftStep{{Title: strings.Repeat("山", 161), Description: "任务"}, {Title: "标题", Description: "任务"}}},
		{"long task", "反馈", "原因", []PathDraftStep{{Title: "标题", Description: strings.Repeat("山", 1201)}, {Title: "标题", Description: "任务"}}},
		{"long feedback", strings.Repeat("山", 801), "原因", pathDraft(2)},
		{"long reason", "反馈", strings.Repeat("山", 501), pathDraft(2)},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := CreatePathAdjustment(ctx, db, "learner", fresh, test.feedback, test.reason, test.steps); !errors.Is(err, ErrPathAdjustmentUnavailable) {
				t.Fatalf("invalid draft accepted: %v", err)
			}
		})
	}
	for _, step := range goal.Steps {
		if _, err := CompleteStep(ctx, db, "learner", goal.ID, step.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ReadPathAdjustmentContext(ctx, db, "learner", goal.ID, 1); !errors.Is(err, ErrPathAdjustmentUnavailable) {
		t.Fatalf("completed goal is adjustable: %v", err)
	}
}

func TestShortLegacyPathCanExpandAndFailedConfirmationRollsBack(t *testing.T) {
	db, _, goal := pathFixture(t, 1)
	ctx := t.Context()
	preview := pathPreview(t, db, goal.ID, 1, 3)
	if len(preview.KeptSteps) != 0 || preview.KeptSteps == nil {
		t.Fatalf("empty kept steps must be an array: %+v", preview)
	}
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER deny_adjustment BEFORE INSERT ON learning_steps WHEN NEW.title='调整阶段1'
		BEGIN SELECT RAISE(ABORT,'local insertion failed'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := ConfirmPathAdjustment(ctx, db, "learner", goal.ID, preview.ID); err == nil {
		t.Fatal("confirmation ignored stage write failure")
	}
	home, err := ReadHome(ctx, db, "learner")
	if err != nil || home.Goals[0].PathVersion != 1 || len(home.Goals[0].Steps) != 1 || home.TotalXP != 0 {
		t.Fatalf("failed confirmation changed the path: %+v %v", home, err)
	}
	versions, err := ListPathVersions(ctx, db, "learner", goal.ID)
	if err != nil || len(versions) != 1 {
		t.Fatalf("failed confirmation left a partial version: %+v %v", versions, err)
	}
	if _, err := db.ExecContext(ctx, "DROP TRIGGER deny_adjustment"); err != nil {
		t.Fatal(err)
	}
	if version, err := ConfirmPathAdjustment(ctx, db, "learner", goal.ID, preview.ID); err != nil || version != 2 {
		t.Fatalf("failed preview could not be retried: %d %v", version, err)
	}
	home, err = ReadHome(ctx, db, "learner")
	if err != nil || len(home.Goals[0].Steps) != 3 || home.Goals[0].PathVersion != 2 {
		t.Fatalf("short legacy path did not expand: %+v %v", home, err)
	}
}

func TestConcurrentPathConfirmationsAndCompletionHaveOneWinner(t *testing.T) {
	db, path, goal := pathFixture(t, 3)
	ctx := t.Context()
	first := pathPreview(t, db, goal.ID, 1, 3)
	secondPreview := pathPreview(t, db, goal.ID, 1, 3)
	second, err := OpenSQLite(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	type result struct {
		id      string
		version int
		err     error
	}
	results := make(chan result, 8)
	for i, preview := range []PathAdjustment{first, secondPreview} {
		go func(db *sql.DB, id string) {
			version, err := ConfirmPathAdjustment(ctx, db, "learner", goal.ID, id)
			results <- result{id, version, err}
		}([]*sql.DB{db, second}[i], preview.ID)
	}
	var winner string
	var changed int
	for range 2 {
		result := <-results
		if result.err == nil && result.version == 2 {
			winner = result.id
		} else if errors.Is(result.err, ErrPathChanged) {
			changed++
		} else {
			t.Fatalf("concurrent confirmation: %+v", result)
		}
	}
	if winner == "" || changed != 1 {
		t.Fatalf("competing previews both applied: winner=%q conflicts=%d", winner, changed)
	}
	for i := range 8 {
		go func(db *sql.DB) {
			version, err := ConfirmPathAdjustment(ctx, db, "learner", goal.ID, winner)
			results <- result{winner, version, err}
		}([]*sql.DB{db, second}[i%2])
	}
	for range 8 {
		if result := <-results; result.err != nil || result.version != 2 {
			t.Fatalf("successful confirmation retry: %+v", result)
		}
	}
	versions, err := ListPathVersions(ctx, db, "learner", goal.ID)
	if err != nil || len(versions) != 2 {
		t.Fatalf("confirmation replay created versions: %+v %v", versions, err)
	}

	raceDB, racePath, raceGoal := pathFixture(t, 3)
	racePreview := pathPreview(t, raceDB, raceGoal.ID, 1, 3)
	raceSecond, err := OpenSQLite(ctx, racePath)
	if err != nil {
		t.Fatal(err)
	}
	defer raceSecond.Close()
	confirmation := make(chan error, 1)
	completion := make(chan error, 1)
	go func() {
		_, err := ConfirmPathAdjustment(ctx, raceDB, "learner", raceGoal.ID, racePreview.ID)
		confirmation <- err
	}()
	go func() {
		_, err := CompleteStep(ctx, raceSecond, "learner", raceGoal.ID, raceGoal.Steps[0].ID)
		completion <- err
	}()
	confirmErr, completeErr := <-confirmation, <-completion
	if !((confirmErr == nil && errors.Is(completeErr, ErrPathChanged)) || (errors.Is(confirmErr, ErrPathChanged) && completeErr == nil)) {
		t.Fatalf("completion and replacement were not serialized: confirm=%v complete=%v", confirmErr, completeErr)
	}
	home, err := ReadHome(ctx, raceDB, "learner")
	if err != nil || (confirmErr == nil && home.TotalXP != 0) || (completeErr == nil && home.TotalXP != 10) {
		t.Fatalf("concurrent change lost or added XP: %+v %v", home, err)
	}
}
