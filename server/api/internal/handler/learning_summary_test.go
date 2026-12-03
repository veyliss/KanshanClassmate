package handler

import (
	"net/http"
	"net/url"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"kanshan.local/api/internal/repository"
)

func summaryQuery(date, zone string) string {
	return "/learning-summary?" + url.Values{"date": {date}, "timezone": {zone}}.Encode()
}

func TestLearningSummaryValidatesDateAndTimezoneThroughRouter(t *testing.T) {
	db, err := repository.OpenSQLite(t.Context(), filepath.Join(t.TempDir(), "summary-validation.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	router := NewRouter(db, nil)
	unauthorized := callLearning(t, router, http.MethodGet, summaryQuery("2026-12-03", "UTC"), nil, "", "", http.StatusUnauthorized)
	if payload[map[string]string](t, unauthorized)["code"] != "unauthorized" || unauthorized.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("learning summary bypassed session middleware")
	}
	cookie := callLearning(t, router, http.MethodPost, "/session", nil, "", "", http.StatusOK).Result().Cookies()[0]
	for _, test := range []struct{ name, path string }{
		{"missing both", "/learning-summary"},
		{"missing date", "/learning-summary?timezone=UTC"},
		{"missing timezone", "/learning-summary?date=2026-12-03"},
		{"empty date", summaryQuery("", "UTC")},
		{"empty timezone", summaryQuery("2026-12-03", "")},
		{"zero year", summaryQuery("0000-01-01", "UTC")},
		{"five digit year", summaryQuery("10000-01-01", "UTC")},
		{"short year", summaryQuery("26-12-03", "UTC")},
		{"short month", summaryQuery("2026-2-03", "UTC")},
		{"short day", summaryQuery("2026-12-3", "UTC")},
		{"non leap day", summaryQuery("2026-02-29", "UTC")},
		{"invalid leap day", summaryQuery("2024-02-30", "UTC")},
		{"invalid month", summaryQuery("2026-13-01", "UTC")},
		{"zero day", summaryQuery("2026-01-00", "UTC")},
		{"date whitespace", summaryQuery(" 2026-12-03", "UTC")},
		{"timestamp", summaryQuery("2026-12-03T00:00:00Z", "UTC")},
		{"server local timezone", summaryQuery("2026-12-03", "Local")},
		{"unknown timezone", summaryQuery("2026-12-03", "Mars/Olympus")},
		{"numeric timezone", summaryQuery("2026-12-03", "+08:00")},
		{"timezone path traversal", summaryQuery("2026-12-03", "../UTC")},
		{"timezone whitespace", summaryQuery("2026-12-03", "UTC ")},
		{"repeated date", summaryQuery("2026-12-03", "UTC") + "&date=2026-12-04"},
		{"repeated timezone", summaryQuery("2026-12-03", "UTC") + "&timezone=Local"},
		{"malformed repeated timezone", summaryQuery("2026-12-03", "UTC") + "&timezone=%ZZ"},
		{"malformed query parameter", summaryQuery("2026-12-03", "UTC") + "&extra=%ZZ"},
		{"query semicolon", summaryQuery("2026-12-03", "UTC") + ";Local"},
	} {
		t.Run(test.name, func(t *testing.T) {
			response := callLearning(t, router, http.MethodGet, test.path, cookie, "", "", http.StatusBadRequest)
			problem := payload[map[string]string](t, response)
			if problem["code"] != "invalid_request" || problem["message"] == "" {
				t.Fatalf("unexpected validation error: %+v", problem)
			}
		})
	}
	for _, test := range []struct{ date, zone string }{
		{"0001-01-01", "UTC"},
		{"9999-12-31", "UTC"},
		{"2024-02-29", "US/Eastern"},
		{"2000-02-29", "Asia/Shanghai"},
		{"2026-12-03", "Etc/GMT+8"},
	} {
		t.Run(test.date+"/"+test.zone, func(t *testing.T) {
			response := callLearning(t, router, http.MethodGet, summaryQuery(test.date, test.zone), cookie, "", "", http.StatusOK)
			summary := payload[repository.DailySummary](t, response)
			if summary.Date != test.date || summary.Timezone != test.zone || summary.TotalXP != 0 || summary.CompletedCount != 0 || summary.Records == nil || len(summary.Records) != 0 || summary.NextTask != nil {
				t.Fatalf("invalid empty daily summary: %+v", summary)
			}
			if response.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("learning summary can be cached across sessions")
			}
		})
	}
}

func TestLearningSummaryMatchesCompletedStepsThroughRouter(t *testing.T) {
	db, err := repository.OpenSQLite(t.Context(), filepath.Join(t.TempDir(), "summary-workflow.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	router := NewRouter(db, nil)
	session := callLearning(t, router, http.MethodPost, "/session", nil, "", "", http.StatusOK)
	ownerID, owner := payload[map[string]string](t, session)["user_id"], session.Result().Cookies()[0]
	other := callLearning(t, router, http.MethodPost, "/session", nil, "", "", http.StatusOK).Result().Cookies()[0]
	goal, err := repository.CreateGoal(t.Context(), db, ownerID, "summary-goal", "理解 Go 的并发", []repository.Step{
		{Title: "理解 Channel", Description: "解释发送与接收"},
		{Title: "练习 Select", Description: "处理多个通道"},
		{Title: "检验并发", Description: "解释执行顺序"},
	})
	if err != nil {
		t.Fatal(err)
	}
	completionPath := "/goals/" + goal.ID + "/steps/" + goal.Steps[0].ID + "/completion"
	completion := payload[repository.Completion](t, callLearning(t, router, http.MethodPut, completionPath, owner, "", "", http.StatusOK))
	replay := payload[repository.Completion](t, callLearning(t, router, http.MethodPut, completionPath, owner, "", "", http.StatusOK))
	if replay != completion {
		t.Fatalf("completion retry changed the daily record: %+v vs %+v", replay, completion)
	}
	completedAt, err := time.Parse(time.RFC3339, completion.CompletedAt)
	if err != nil {
		t.Fatal(err)
	}
	date := completedAt.UTC().Format(time.DateOnly)
	summary := payload[repository.DailySummary](t, callLearning(t, router, http.MethodGet, summaryQuery(date, "UTC"), owner, "", "", http.StatusOK))
	if summary.Date != date || summary.Timezone != "UTC" || summary.TotalXP != completion.XPAwarded || summary.CompletedCount != 1 || len(summary.Records) != 1 {
		t.Fatalf("daily totals disagree with completion: %+v", summary)
	}
	wantRecord := repository.DailySummaryRecord{
		GoalID: goal.ID, GoalTitle: goal.Title, StepID: goal.Steps[0].ID, StepTitle: goal.Steps[0].Title,
		XPAwarded: completion.XPAwarded, CompletedAt: completion.CompletedAt,
	}
	if summary.Records[0] != wantRecord {
		t.Fatalf("record lost completion or titles: %+v", summary.Records[0])
	}
	wantNext := &repository.DailySummaryTask{
		GoalID: goal.ID, GoalTitle: goal.Title, StepID: goal.Steps[1].ID, StepTitle: goal.Steps[1].Title, StepPosition: 2, StepCount: 3,
	}
	if !reflect.DeepEqual(summary.NextTask, wantNext) {
		t.Fatalf("incorrect next task: %+v", summary.NextTask)
	}
	home := payload[repository.Home](t, callLearning(t, router, http.MethodGet, "/home", owner, "", "", http.StatusOK))
	if home.TotalXP != summary.TotalXP {
		t.Fatalf("home and daily XP disagree: %d vs %d", home.TotalXP, summary.TotalXP)
	}
	future := payload[repository.DailySummary](t, callLearning(t, router, http.MethodGet, summaryQuery("9999-12-31", "UTC"), owner, "", "", http.StatusOK))
	if future.TotalXP != 0 || future.CompletedCount != 0 || future.Records == nil || len(future.Records) != 0 || !reflect.DeepEqual(future.NextTask, wantNext) {
		t.Fatalf("empty date changed the current task: %+v", future)
	}
	foreign := payload[repository.DailySummary](t, callLearning(t, router, http.MethodGet, summaryQuery(date, "UTC"), other, "", "", http.StatusOK))
	if foreign.TotalXP != 0 || foreign.CompletedCount != 0 || foreign.Records == nil || len(foreign.Records) != 0 || foreign.NextTask != nil {
		t.Fatalf("summary exposed another user's progress: %+v", foreign)
	}
}
