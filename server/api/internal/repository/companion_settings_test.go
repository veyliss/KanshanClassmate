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

func companionFixture(t *testing.T) (*sql.DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "companion.db")
	db, err := OpenSQLite(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.ExecContext(t.Context(), "INSERT INTO users(id,session_token_hash) VALUES('learner',randomblob(32)),('other',randomblob(32))"); err != nil {
		t.Fatal(err)
	}
	return db, path
}

func companionBool(value bool) *bool { return &value }

func companionGoal(t *testing.T, db *sql.DB) {
	t.Helper()
	_, err := db.ExecContext(t.Context(), `INSERT INTO learning_goals(id,user_id,client_request_id,input) VALUES('goal','learner','goal','学习 Go');
	INSERT INTO learning_steps(id,goal_id,position,title,description) VALUES('step-1','goal',1,'基础','掌握类型'),('step-2','goal',2,'Channel','理解同步');
	INSERT INTO conversations(id,user_id,goal_id) VALUES('chat','learner','goal');
	INSERT INTO learning_records(step_id,xp_awarded) VALUES('step-1',10);`)
	if err != nil {
		t.Fatal(err)
	}
}

func companionLastGreeting(t *testing.T, db *sql.DB, userID string) string {
	t.Helper()
	var last sql.NullString
	err := db.QueryRowContext(t.Context(), "SELECT last_greeted_at FROM companion_settings WHERE user_id=?", userID).Scan(&last)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	return last.String
}

func TestCompanionSettingsDefaultsPartialUpdateAndReopen(t *testing.T) {
	db, path := companionFixture(t)
	ctx := t.Context()
	defaults := CompanionSettings{GreetingsEnabled: true}
	settings, err := GetCompanionSettings(ctx, db, "learner")
	if err != nil || settings != defaults {
		t.Fatalf("missing row defaults: %+v %v", settings, err)
	}
	settings, err = UpdateCompanionSettings(ctx, db, "learner", CompanionSettingsPatch{GreetingsEnabled: companionBool(false)})
	if err != nil || settings != (CompanionSettings{}) {
		t.Fatalf("disable update: %+v %v", settings, err)
	}
	settings, err = UpdateCompanionSettings(ctx, db, "learner", CompanionSettingsPatch{DoNotDisturb: companionBool(true)})
	if err != nil || settings != (CompanionSettings{DoNotDisturb: true}) {
		t.Fatalf("partial update lost omitted fields: %+v %v", settings, err)
	}
	settings, err = UpdateCompanionSettings(ctx, db, "learner", CompanionSettingsPatch{Resting: companionBool(true)})
	if err != nil || settings != (CompanionSettings{DoNotDisturb: true, Resting: true}) {
		t.Fatalf("rest update lost omitted fields: %+v %v", settings, err)
	}
	unchanged, err := UpdateCompanionSettings(ctx, db, "learner", CompanionSettingsPatch{})
	if err != nil || unchanged != settings {
		t.Fatalf("empty patch changed settings: %+v %v", unchanged, err)
	}
	other, err := GetCompanionSettings(ctx, db, "other")
	if err != nil || other != defaults {
		t.Fatalf("settings leaked across users: %+v %v", other, err)
	}
	if _, err := GetCompanionSettings(ctx, db, "missing"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("unknown user read: %v", err)
	}
	if _, err := UpdateCompanionSettings(ctx, db, "missing", CompanionSettingsPatch{Resting: companionBool(true)}); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("unknown user write: %v", err)
	}
	if _, err := ClaimOnlineGreeting(ctx, db, "missing", time.Now()); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("unknown user claim: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenSQLite(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	restored, err := GetCompanionSettings(ctx, reopened, "learner")
	if err != nil || restored != settings {
		t.Fatalf("settings changed after reopen: %+v %v", restored, err)
	}
}

func TestOnlineGreetingRollingWindowDoesNotChargeBlockedClaims(t *testing.T) {
	db, path := companionFixture(t)
	ctx := t.Context()
	now := time.Date(2026, 12, 3, 9, 0, 0, 123456789, time.UTC)
	for _, test := range []struct {
		patch CompanionSettingsPatch
		want  CompanionSettings
	}{
		{CompanionSettingsPatch{GreetingsEnabled: companionBool(false)}, CompanionSettings{}},
		{CompanionSettingsPatch{GreetingsEnabled: companionBool(true), Resting: companionBool(true)}, CompanionSettings{GreetingsEnabled: true, Resting: true}},
		{CompanionSettingsPatch{Resting: companionBool(false), DoNotDisturb: companionBool(true)}, CompanionSettings{GreetingsEnabled: true, DoNotDisturb: true}},
	} {
		if _, err := UpdateCompanionSettings(ctx, db, "learner", test.patch); err != nil {
			t.Fatal(err)
		}
		claim, err := ClaimOnlineGreeting(ctx, db, "learner", now)
		if err != nil || claim.Greeting != nil || claim.Settings != test.want || companionLastGreeting(t, db, "learner") != "" {
			t.Fatalf("blocked claim used frequency or returned stale settings: %+v %v", claim, err)
		}
	}
	if _, err := UpdateCompanionSettings(ctx, db, "learner", CompanionSettingsPatch{DoNotDisturb: companionBool(false)}); err != nil {
		t.Fatal(err)
	}
	claim, err := ClaimOnlineGreeting(ctx, db, "learner", now.In(time.FixedZone("offset", 8*60*60)))
	if err != nil || claim.Greeting == nil || claim.Greeting.Message == "" || claim.Greeting.GoalID != nil || claim.Greeting.StepID != nil {
		t.Fatalf("first generic greeting: %+v %v", claim, err)
	}
	if last := companionLastGreeting(t, db, "learner"); last != now.Format(time.RFC3339Nano) {
		t.Fatalf("claim timestamp lost UTC precision: %q", last)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = OpenSQLite(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	beforeBoundary, err := ClaimOnlineGreeting(ctx, db, "learner", now.Add(24*time.Hour-time.Nanosecond))
	if err != nil || beforeBoundary.Greeting != nil {
		t.Fatalf("greeting repeated before 24h: %+v %v", beforeBoundary, err)
	}
	atBoundary, err := ClaimOnlineGreeting(ctx, db, "learner", now.Add(24*time.Hour))
	if err != nil || atBoundary.Greeting == nil {
		t.Fatalf("24h boundary was not eligible: %+v %v", atBoundary, err)
	}
	backwards, err := ClaimOnlineGreeting(ctx, db, "learner", now.Add(time.Hour))
	if err != nil || backwards.Greeting != nil || companionLastGreeting(t, db, "learner") != now.Add(24*time.Hour).Format(time.RFC3339Nano) {
		t.Fatalf("clock rollback bypassed cooldown: %+v %v", backwards, err)
	}
	if _, err := UpdateCompanionSettings(ctx, db, "learner", CompanionSettingsPatch{Resting: companionBool(true)}); err != nil {
		t.Fatal(err)
	}
	blocked, err := ClaimOnlineGreeting(ctx, db, "learner", now.Add(48*time.Hour))
	if err != nil || blocked.Greeting != nil || companionLastGreeting(t, db, "learner") != now.Add(24*time.Hour).Format(time.RFC3339Nano) {
		t.Fatalf("resting advanced the previous claim time: %+v %v", blocked, err)
	}
	if _, err := UpdateCompanionSettings(ctx, db, "learner", CompanionSettingsPatch{Resting: companionBool(false)}); err != nil {
		t.Fatal(err)
	}
	resumed, err := ClaimOnlineGreeting(ctx, db, "learner", now.Add(48*time.Hour))
	if err != nil || resumed.Greeting == nil || resumed.Settings.Resting {
		t.Fatalf("resume did not retain eligibility: %+v %v", resumed, err)
	}
	for _, enabled := range []bool{false, true} {
		if _, err := UpdateCompanionSettings(ctx, db, "learner", CompanionSettingsPatch{GreetingsEnabled: companionBool(enabled)}); err != nil {
			t.Fatal(err)
		}
	}
	reenabled, err := ClaimOnlineGreeting(ctx, db, "learner", now.Add(49*time.Hour))
	if err != nil || reenabled.Greeting != nil {
		t.Fatalf("toggling settings reset the cooldown: %+v %v", reenabled, err)
	}
}

func TestOnlineGreetingUsesCurrentProgressWithoutChangingIt(t *testing.T) {
	db, _ := companionFixture(t)
	companionGoal(t, db)
	ctx := t.Context()
	before, err := ReadHome(ctx, db, "learner")
	if err != nil {
		t.Fatal(err)
	}
	summary, err := ReadDailySummary(ctx, db, "learner", time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC), time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	claim, err := ClaimOnlineGreeting(ctx, db, "learner", time.Now())
	if err != nil || claim.Greeting == nil || claim.Greeting.GoalID == nil || claim.Greeting.StepID == nil {
		t.Fatalf("linked greeting: %+v %v", claim, err)
	}
	if summary.NextTask == nil || *claim.Greeting.GoalID != summary.NextTask.GoalID || *claim.Greeting.StepID != summary.NextTask.StepID || !strings.Contains(claim.Greeting.Message, summary.NextTask.StepTitle) {
		t.Fatalf("greeting did not use the same current task as the daily summary: %+v %+v", claim, summary.NextTask)
	}
	after, err := ReadHome(ctx, db, "learner")
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("greeting changed progress: before=%+v after=%+v error=%v", before, after, err)
	}
}

func TestConcurrentGreetingClaimsAndPartialSettingsUpdates(t *testing.T) {
	db, path := companionFixture(t)
	ctx := t.Context()
	second, err := OpenSQLite(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	connections := []*sql.DB{db, second}
	now := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	type result struct {
		claim GreetingClaim
		err   error
	}
	results := make(chan result, 12)
	for i := range 12 {
		go func(db *sql.DB) {
			claim, err := ClaimOnlineGreeting(ctx, db, "learner", now)
			results <- result{claim, err}
		}(connections[i%2])
	}
	var greetings int
	for range 12 {
		saved := <-results
		if saved.err != nil || saved.claim.Settings != (CompanionSettings{GreetingsEnabled: true}) {
			t.Fatalf("concurrent claim: %+v %v", saved.claim, saved.err)
		}
		if saved.claim.Greeting != nil {
			greetings++
		}
	}
	if greetings != 1 {
		t.Fatalf("concurrent renderers claimed %d greetings", greetings)
	}
	other, err := ClaimOnlineGreeting(ctx, db, "other", now)
	if err != nil || other.Greeting == nil {
		t.Fatalf("another user's eligibility was consumed: %+v %v", other, err)
	}
	updates := make(chan error, 3)
	for i, patch := range []CompanionSettingsPatch{
		{GreetingsEnabled: companionBool(false)}, {DoNotDisturb: companionBool(true)}, {Resting: companionBool(true)},
	} {
		go func(db *sql.DB, patch CompanionSettingsPatch) {
			_, err := UpdateCompanionSettings(ctx, db, "learner", patch)
			updates <- err
		}(connections[i%2], patch)
	}
	for range 3 {
		if err := <-updates; err != nil {
			t.Fatal(err)
		}
	}
	settings, err := GetCompanionSettings(ctx, db, "learner")
	if err != nil || settings != (CompanionSettings{DoNotDisturb: true, Resting: true}) || companionLastGreeting(t, db, "learner") != now.Format(time.RFC3339Nano) {
		t.Fatalf("partial updates lost another patch or cooldown: %+v %v", settings, err)
	}
}

func TestOnlySuccessfulSleepyRepliesPersistResting(t *testing.T) {
	db, _ := companionFixture(t)
	companionGoal(t, db)
	ctx := t.Context()
	before, err := ReadHome(ctx, db, "learner")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	if _, err := ClaimOnlineGreeting(ctx, db, "learner", now); err != nil {
		t.Fatal(err)
	}
	if _, err := UpdateCompanionSettings(ctx, db, "learner", CompanionSettingsPatch{GreetingsEnabled: companionBool(false), DoNotDisturb: companionBool(true)}); err != nil {
		t.Fatal(err)
	}
	finish := func(key, status, state string) {
		t.Helper()
		round, err := StartReply(ctx, db, "learner", "chat", key, key, "step-2")
		if err != nil {
			t.Fatal(err)
		}
		round.Reply.Content, round.Reply.Status, round.Reply.State = "已保存的回复", status, state
		if err := FinishReply(ctx, db, "learner", round.Reply, nil); err != nil {
			t.Fatal(err)
		}
	}
	finish("rest", "completed", "sleepy")
	finish("ordinary", "completed", "idle")
	settings, err := GetCompanionSettings(ctx, db, "learner")
	if err != nil || settings != (CompanionSettings{DoNotDisturb: true, Resting: true}) || companionLastGreeting(t, db, "learner") != now.Format(time.RFC3339Nano) {
		t.Fatalf("successful rest or ordinary reply lost settings/cooldown: %+v %v", settings, err)
	}
	if _, err := UpdateCompanionSettings(ctx, db, "learner", CompanionSettingsPatch{Resting: companionBool(false)}); err != nil {
		t.Fatal(err)
	}
	replay, err := StartReply(ctx, db, "learner", "chat", "rest", "rest", "step-2")
	if err != nil || replay.Reply.Status != "completed" {
		t.Fatalf("completed rest replay: %+v %v", replay, err)
	}
	finish("failed-rest", "failed", "sleepy")
	settings, err = GetCompanionSettings(ctx, db, "learner")
	if err != nil || settings.Resting || settings.GreetingsEnabled || !settings.DoNotDisturb {
		t.Fatalf("replay/failed reply resumed resting or changed preferences: %+v %v", settings, err)
	}
	after, err := ReadHome(ctx, db, "learner")
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("resting changed learning progress: before=%+v after=%+v error=%v", before, after, err)
	}
}

func TestSleepySettingsFailureRollsBackReplyCompletion(t *testing.T) {
	db, _ := companionFixture(t)
	companionGoal(t, db)
	ctx := t.Context()
	_, err := db.ExecContext(ctx, `CREATE TRIGGER deny_rest BEFORE INSERT ON companion_settings WHEN NEW.resting=1
		BEGIN SELECT RAISE(ABORT,'local settings write failed'); END`)
	if err != nil {
		t.Fatal(err)
	}
	round, err := StartReply(ctx, db, "learner", "chat", "rest", "先休息一下", "step-2")
	if err != nil {
		t.Fatal(err)
	}
	round.Reply.Content, round.Reply.Status, round.Reply.State = "今天先休息。", "completed", "sleepy"
	if err := FinishReply(ctx, db, "learner", round.Reply, nil); err == nil {
		t.Fatal("completion ignored failed settings persistence")
	}
	history, err := ChatHistory(ctx, db, "learner", "chat")
	if err != nil || len(history) != 2 || history[1].Status != "streaming" {
		t.Fatalf("failed settings write committed the reply: %+v %v", history, err)
	}
	round.Reply.Status = "failed"
	if err := FinishReply(ctx, db, "learner", round.Reply, nil); err != nil {
		t.Fatal(err)
	}
	settings, err := GetCompanionSettings(ctx, db, "learner")
	if err != nil || settings != (CompanionSettings{GreetingsEnabled: true}) {
		t.Fatalf("failed rest left persistent resting: %+v %v", settings, err)
	}
}
