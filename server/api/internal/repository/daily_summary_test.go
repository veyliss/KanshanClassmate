package repository

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
	"time"
	_ "time/tzdata"
)

func summaryDate(t *testing.T, value string) time.Time {
	t.Helper()
	date, err := time.Parse(time.DateOnly, value)
	if err != nil {
		t.Fatal(err)
	}
	return date
}

func summaryLocation(t *testing.T, name string) *time.Location {
	t.Helper()
	location, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return location
}

func TestDailySummaryRangesFollowActualLocalDays(t *testing.T) {
	for _, test := range []struct {
		name, date, zone, start string
		hours                   int
	}{
		{"Shanghai midnight", "2026-12-03", "Asia/Shanghai", "2026-12-02T16:00:00Z", 24},
		{"spring forward", "2024-03-10", "America/New_York", "2024-03-10T05:00:00Z", 23},
		{"fall back", "2024-11-03", "America/New_York", "2024-11-03T04:00:00Z", 25},
		{"midnight jump", "2018-11-04", "America/Sao_Paulo", "2018-11-04T03:00:00Z", 23},
		{"skipped day", "2011-12-30", "Pacific/Apia", "", 0},
		{"extrapolated leap year end", "2040-12-31", "America/New_York", "2040-12-31T05:00:00Z", 24},
		{"first year", "0001-01-01", "America/New_York", "0001-01-01T04:56:02Z", 24},
		{"last year", "9999-12-31", "America/New_York", "9999-12-31T05:00:00Z", 24},
	} {
		t.Run(test.name, func(t *testing.T) {
			location := summaryLocation(t, test.zone)
			ranges := dailySummaryRanges(summaryDate(t, test.date), location)
			if test.hours == 0 {
				if len(ranges) != 0 {
					t.Fatalf("nonexistent local day has UTC ranges: %+v", ranges)
				}
				return
			}
			start, err := time.Parse(time.RFC3339, test.start)
			if err != nil {
				t.Fatal(err)
			}
			end := start.Add(time.Duration(test.hours) * time.Hour)
			if len(ranges) != 1 || !ranges[0].start.Equal(start) || !ranges[0].end.Equal(end) {
				t.Fatalf("wrong merged range: %+v, want [%s,%s)", ranges, start, end)
			}
			for _, instant := range []time.Time{start, end.Add(-time.Second)} {
				if instant.In(location).Format(time.DateOnly) != test.date {
					t.Fatalf("included instant is not in the requested day: %s", instant)
				}
			}
			for _, instant := range []time.Time{start.Add(-time.Second), end} {
				if instant.In(location).Format(time.DateOnly) == test.date {
					t.Fatalf("excluded instant is in the requested day: %s", instant)
				}
			}
		})
	}
}

func dailySummaryFixture(t *testing.T) *sql.DB {
	t.Helper()
	db, err := OpenSQLite(t.Context(), filepath.Join(t.TempDir(), "summary.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.ExecContext(t.Context(), "INSERT INTO users(id,session_token_hash) VALUES('learner',randomblob(32)),('other',randomblob(32))"); err != nil {
		t.Fatal(err)
	}
	return db
}

func summaryGoal(t *testing.T, db *sql.DB, id, owner, status, created string, count int) []string {
	t.Helper()
	_, err := db.ExecContext(t.Context(), `INSERT INTO learning_goals(id,user_id,client_request_id,input,status,created_at)
		VALUES(?,?,?,?,?,?); INSERT INTO conversations(id,user_id,goal_id) VALUES(?,?,?)`,
		id, owner, id, "目标 "+id, status, created, "chat-"+id, owner, id)
	if err != nil {
		t.Fatal(err)
	}
	steps := make([]string, 0, count)
	for position := 1; position <= count; position++ {
		stepID := fmt.Sprintf("%s-%d", id, position)
		if _, err := db.ExecContext(t.Context(), "INSERT INTO learning_steps(id,goal_id,position,title,description) VALUES(?,?,?,?,?)",
			stepID, id, position, "阶段 "+stepID, "完成练习"); err != nil {
			t.Fatal(err)
		}
		steps = append(steps, stepID)
	}
	return steps
}

func summaryCompletion(t *testing.T, db *sql.DB, stepID, at string, xp int) {
	t.Helper()
	if _, err := db.ExecContext(t.Context(), "INSERT INTO learning_records(step_id,xp_awarded,completed_at) VALUES(?,?,?)", stepID, xp, at); err != nil {
		t.Fatal(err)
	}
}

func TestDailySummaryUsesHalfOpenUTCRanges(t *testing.T) {
	for _, test := range []struct {
		name, date, zone, start string
		hours                   int
	}{
		{"Shanghai midnight", "2026-12-03", "Asia/Shanghai", "2026-12-02T16:00:00Z", 24},
		{"year boundary", "2026-01-01", "Asia/Shanghai", "2025-12-31T16:00:00Z", 24},
		{"23 hour day", "2024-03-10", "America/New_York", "2024-03-10T05:00:00Z", 23},
		{"25 hour day", "2024-11-03", "America/New_York", "2024-11-03T04:00:00Z", 25},
		{"missing midnight", "2018-11-04", "America/Sao_Paulo", "2018-11-04T03:00:00Z", 23},
	} {
		t.Run(test.name, func(t *testing.T) {
			db := dailySummaryFixture(t)
			steps := summaryGoal(t, db, "owned", "learner", "active", "2000-01-01 00:00:00", 5)
			foreign := summaryGoal(t, db, "foreign", "other", "active", "2000-01-02 00:00:00", 1)
			start, err := time.Parse(time.RFC3339, test.start)
			if err != nil {
				t.Fatal(err)
			}
			end := start.Add(time.Duration(test.hours) * time.Hour)
			summaryCompletion(t, db, steps[0], start.Add(-time.Second).Format("2006-01-02 15:04:05"), 1)
			summaryCompletion(t, db, steps[1], start.In(time.FixedZone("test-offset", 8*60*60)).Format(time.RFC3339), 2)
			summaryCompletion(t, db, steps[2], end.Add(-time.Second).Format(time.RFC3339), 3)
			summaryCompletion(t, db, steps[3], end.Format("2006-01-02 15:04:05"), 4)
			summaryCompletion(t, db, foreign[0], start.Format(time.RFC3339), 1000)
			before, err := ReadHome(t.Context(), db, "learner")
			if err != nil {
				t.Fatal(err)
			}

			summary, err := ReadDailySummary(t.Context(), db, "learner", summaryDate(t, test.date), summaryLocation(t, test.zone))
			if err != nil {
				t.Fatal(err)
			}
			if summary.Date != test.date || summary.Timezone != test.zone || summary.TotalXP != 5 || summary.CompletedCount != 2 || len(summary.Records) != 2 {
				t.Fatalf("wrong daily totals or metadata: %+v", summary)
			}
			if summary.Records[0].StepID != steps[2] || summary.Records[1].StepID != steps[1] || summary.Records[1].CompletedAt != start.Format(time.RFC3339) {
				t.Fatalf("wrong records, order or normalized UTC timestamp: %+v", summary.Records)
			}
			if summary.Records[0].GoalID != "owned" || summary.Records[0].GoalTitle != "目标 owned" || summary.Records[0].StepTitle != "阶段 "+steps[2] {
				t.Fatalf("missing record context: %+v", summary.Records[0])
			}
			if summary.NextTask == nil || summary.NextTask.StepID != steps[4] || summary.NextTask.StepPosition != 5 || summary.NextTask.StepCount != 5 {
				t.Fatalf("wrong next task: %+v", summary.NextTask)
			}
			after, err := ReadHome(t.Context(), db, "learner")
			if err != nil || !reflect.DeepEqual(before, after) {
				t.Fatalf("summary changed persisted learning progress: before=%+v after=%+v error=%v", before, after, err)
			}
		})
	}
}

func TestDailySummarySkippedDayStillReturnsCurrentTask(t *testing.T) {
	db := dailySummaryFixture(t)
	historical := summaryGoal(t, db, "historical", "learner", "active", "2011-12-01 00:00:00", 1)
	current := summaryGoal(t, db, "current", "learner", "active", "2026-12-01 00:00:00", 2)
	summaryCompletion(t, db, historical[0], "2011-12-30T12:00:00Z", 10)
	summary, err := ReadDailySummary(t.Context(), db, "learner", summaryDate(t, "2011-12-30"), summaryLocation(t, "Pacific/Apia"))
	if err != nil {
		t.Fatal(err)
	}
	if summary.Date != "2011-12-30" || summary.Timezone != "Pacific/Apia" || summary.TotalXP != 0 || summary.CompletedCount != 0 || summary.Records == nil || len(summary.Records) != 0 {
		t.Fatalf("skipped day was not empty: %+v", summary)
	}
	if summary.NextTask == nil || summary.NextTask.GoalID != "current" || summary.NextTask.StepID != current[0] || summary.NextTask.StepPosition != 1 || summary.NextTask.StepCount != 2 {
		t.Fatalf("historical date changed the current task: %+v", summary.NextTask)
	}
}

func TestDailySummaryExtremeYearsIncludeStoredRecords(t *testing.T) {
	for _, day := range []string{"0001-01-01", "9999-12-31"} {
		t.Run(day, func(t *testing.T) {
			db := dailySummaryFixture(t)
			steps := summaryGoal(t, db, "owned", "learner", "active", "2000-01-01 00:00:00", 1)
			summaryCompletion(t, db, steps[0], day+"T12:34:56Z", 7)
			summary, err := ReadDailySummary(t.Context(), db, "learner", summaryDate(t, day), time.UTC)
			if err != nil || summary.TotalXP != 7 || summary.CompletedCount != 1 || len(summary.Records) != 1 || summary.NextTask != nil {
				t.Fatalf("extreme date lost its record: %+v %v", summary, err)
			}
			if summary.Records[0].CompletedAt != day+"T12:34:56Z" {
				t.Fatalf("extreme timestamp changed: %+v", summary.Records[0])
			}
		})
	}
}

func TestDailySummaryUsesAllOwnedRecordsAndLatestLearnableGoal(t *testing.T) {
	db := dailySummaryFixture(t)
	var recorded []string
	for goal := 0; goal < 5; goal++ {
		status := "active"
		if goal == 4 {
			status = "archived"
		}
		steps := summaryGoal(t, db, fmt.Sprintf("finished-%d", goal), "learner", status, "2026-12-01 00:00:00", 5)
		for _, stepID := range steps {
			recorded = append(recorded, stepID)
			summaryCompletion(t, db, stepID, "2026-12-03T01:00:00Z", len(recorded))
		}
	}
	older := summaryGoal(t, db, "older", "learner", "active", "2026-12-01 12:00:00", 2)
	current := summaryGoal(t, db, "continue", "learner", "active", "2026-12-02 12:00:00", 3)
	summaryCompletion(t, db, current[0], "2026-12-02T01:00:00Z", 11)
	finished := summaryGoal(t, db, "newest-finished", "learner", "active", "2026-12-03 12:00:00", 1)
	summaryCompletion(t, db, finished[0], "2026-12-02T01:00:00Z", 1)
	summaryGoal(t, db, "newest-archived", "learner", "archived", "2026-12-03 13:00:00", 1)
	foreign := summaryGoal(t, db, "foreign", "other", "active", "2026-12-03 14:00:00", 2)
	summaryCompletion(t, db, foreign[0], "2026-12-03T01:00:00Z", 1000)
	date, location := summaryDate(t, "2026-12-03"), summaryLocation(t, "Asia/Shanghai")
	summary, err := ReadDailySummary(t.Context(), db, "learner", date, location)
	if err != nil {
		t.Fatal(err)
	}
	if summary.CompletedCount != 25 || len(summary.Records) != 25 || summary.TotalXP != 325 {
		t.Fatalf("daily records were truncated or included other dates/users: %+v", summary)
	}
	for i, record := range summary.Records {
		if record.StepID != recorded[len(recorded)-1-i] {
			t.Fatalf("equal-time ordering is not stable: %+v", summary.Records)
		}
	}
	if summary.NextTask == nil || summary.NextTask.GoalID != "continue" || summary.NextTask.GoalTitle != "目标 continue" || summary.NextTask.StepID != current[1] || summary.NextTask.StepTitle != "阶段 "+current[1] || summary.NextTask.StepPosition != 2 || summary.NextTask.StepCount != 3 {
		t.Fatalf("did not skip finished/archived/foreign goals: %+v", summary.NextTask)
	}
	repeated, err := ReadDailySummary(t.Context(), db, "learner", date, location)
	if err != nil || !reflect.DeepEqual(summary, repeated) {
		t.Fatalf("repeat read changed the summary: %+v %v", repeated, err)
	}
	other, err := ReadDailySummary(t.Context(), db, "other", date, location)
	if err != nil || other.TotalXP != 1000 || other.CompletedCount != 1 || len(other.Records) != 1 || other.Records[0].StepID != foreign[0] || other.NextTask == nil || other.NextTask.StepID != foreign[1] {
		t.Fatalf("user isolation failed: %+v %v", other, err)
	}
	for _, stepID := range current[1:] {
		summaryCompletion(t, db, stepID, "2026-12-04T01:00:00Z", 10)
	}
	continued, err := ReadDailySummary(t.Context(), db, "learner", date, location)
	if err != nil || continued.NextTask == nil || continued.NextTask.StepID != older[0] || continued.TotalXP != 325 || continued.CompletedCount != 25 {
		t.Fatalf("next task did not follow current progress independently of date: %+v %v", continued, err)
	}
	for _, stepID := range older {
		summaryCompletion(t, db, stepID, "2026-12-04T01:00:00Z", 10)
	}
	complete, err := ReadDailySummary(t.Context(), db, "learner", date, location)
	if err != nil || complete.NextTask != nil || complete.TotalXP != 325 || complete.CompletedCount != 25 {
		t.Fatalf("all active goals complete: %+v %v", complete, err)
	}
}
