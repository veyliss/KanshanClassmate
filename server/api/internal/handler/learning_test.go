package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"kanshan.local/api/internal/provider"
	"kanshan.local/api/internal/repository"
)

type planFunc func(context.Context, string) ([]provider.Step, error)

func (f planFunc) Plan(ctx context.Context, title string) (provider.GoalPlan, error) {
	steps, err := f(ctx, title)
	return provider.GoalPlan{Steps: steps}, err
}

func callLearning(t *testing.T, h http.Handler, method, path string, cookie *http.Cookie, body, key string, status int) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
	if cookie != nil {
		req.AddCookie(cookie)
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	out := httptest.NewRecorder()
	h.ServeHTTP(out, req)
	if out.Code != status {
		t.Fatalf("%s %s: got %d, want %d; %s", method, path, out.Code, status, out.Body.String())
	}
	return out
}

func payload[T any](t *testing.T, r *httptest.ResponseRecorder) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(r.Body.Bytes(), &value); err != nil {
		t.Fatal(err)
	}
	return value
}

func TestLearningWorkflow(t *testing.T) {
	t.Setenv("COOKIE_SECURE", "true")
	ctx := t.Context()
	db, err := repository.OpenSQLite(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	attempts := 0
	router := gin.New()
	registerLearning(router, &learningAPI{db: db, planner: planFunc(func(context.Context, string) ([]provider.Step, error) {
		attempts++
		if attempts == 1 {
			return nil, errors.New("offline")
		}
		return []provider.Step{{Title: "概念", Description: "描述核心概念"}, {Title: "练习", Description: "动手试一试"}, {Title: "检验", Description: "验证结果"}}, nil
	})})
	callLearning(t, router, "GET", "/home", nil, "", "", 401)
	session := callLearning(t, router, "POST", "/session", nil, "", "", 200)
	owner := session.Result().Cookies()[0]
	if !owner.HttpOnly || !owner.Secure || owner.SameSite != http.SameSiteLaxMode || owner.Path != "/api/v1" || owner.MaxAge <= 0 {
		t.Fatal("missing cookie attributes")
	}
	ownerID := payload[map[string]string](t, session)["user_id"]
	if id := payload[map[string]string](t, callLearning(t, router, "POST", "/session", owner, "", "", 200))["user_id"]; id != ownerID {
		t.Fatal("session identity changed")
	}
	other := callLearning(t, router, "POST", "/session", nil, "", "", 200).Result().Cookies()[0]
	title := `{"title":"学习并发"}`
	callLearning(t, router, "POST", "/goals", owner, title, "first", 503)
	empty := payload[repository.Home](t, callLearning(t, router, "GET", "/home", owner, "", "", 200))
	if empty.Goals == nil || len(empty.Goals) != 0 || empty.RecentRecords == nil {
		t.Fatalf("invalid empty home: %+v", empty)
	}
	goal := payload[repository.Goal](t, callLearning(t, router, "POST", "/goals", owner, title, "first", 201))
	replay := payload[repository.Goal](t, callLearning(t, router, "POST", "/goals", owner, title, "first", 201))
	if goal.ID == "" || len(goal.Steps) != 3 || replay.ConversationID != goal.ConversationID || replay.Steps[0].ID != goal.Steps[0].ID || attempts != 2 {
		t.Fatalf("unexpected replay %v", replay)
	}
	callLearning(t, router, "POST", "/goals", owner, `{"title":"其他"}`, "first", 409)
	endpoint := "/goals/" + goal.ID + "/steps/" + goal.Steps[0].ID + "/completion"
	callLearning(t, router, "PUT", endpoint, other, "", "", 404)
	record := payload[repository.Completion](t, callLearning(t, router, "PUT", endpoint, owner, "", "", 200))
	second := payload[repository.Completion](t, callLearning(t, router, "PUT", endpoint, owner, "", "", 200))
	if record != second || record.XPAwarded != 10 {
		t.Fatalf("award changed on replay: %v vs %v", record, second)
	}
	home := payload[repository.Home](t, callLearning(t, router, "GET", "/home", owner, "", "", 200))
	if len(home.Goals) != 1 || !home.Goals[0].Steps[0].Completed || home.CurrentStepID == nil || *home.CurrentStepID != goal.Steps[1].ID || home.TotalXP != 10 || len(home.RecentRecords) != 1 {
		t.Fatalf("bad resumed progress: %+v", home)
	}
	otherHome := payload[repository.Home](t, callLearning(t, router, "GET", "/home", other, "", "", 200))
	if len(otherHome.Goals) != 0 || otherHome.TotalXP != 0 || otherHome.CurrentGoalID != nil {
		t.Fatalf("foreign data: %v", otherHome)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO memories(id,user_id,kind,key,content) VALUES('m',?,'preference','style','举例')`, ownerID); err != nil {
		t.Fatal(err)
	}
	callLearning(t, router, "DELETE", "/memories/m", other, "", "", 204)
	if len(payload[[]repository.Memory](t, callLearning(t, router, "GET", "/memories", owner, "", "", 200))) != 1 {
		t.Fatal("other user deleted memory")
	}
	for i := 0; i < 2; i++ {
		callLearning(t, router, "DELETE", "/memories/m", owner, "", "", 204)
	}
	if len(payload[[]repository.Memory](t, callLearning(t, router, "GET", "/memories", owner, "", "", 200))) != 0 {
		t.Fatal("memory not deleted")
	}
	if _, err := db.ExecContext(ctx, "UPDATE users SET created_at=datetime('now','-31 days') WHERE id=?", ownerID); err != nil {
		t.Fatal(err)
	}
	callLearning(t, router, "GET", "/home", owner, "", "", 401)
}

func TestPlanInFlight(t *testing.T) {
	db, err := repository.OpenSQLite(t.Context(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	started, finish := make(chan struct{}), make(chan struct{})
	r := gin.New()
	registerLearning(r, &learningAPI{db: db, planner: planFunc(func(context.Context, string) ([]provider.Step, error) {
		close(started)
		<-finish
		return nil, errors.New("offline")
	})})
	cookie := callLearning(t, r, "POST", "/session", nil, "", "", 200).Result().Cookies()[0]
	first := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/goals", strings.NewReader(`{"title":"one"}`))
	req.AddCookie(cookie)
	req.Header.Set("Idempotency-Key", "key")
	done := make(chan struct{})
	go func() { r.ServeHTTP(first, req); close(done) }()
	<-started
	for _, test := range []struct{ body, code string }{{`{"title":"one"}`, "in_progress"}, {`{"title":"two"}`, "idempotency_conflict"}} {
		got := payload[map[string]string](t, callLearning(t, r, "POST", "/goals", cookie, test.body, "key", 409))
		if got["code"] != test.code {
			t.Errorf("got %v want %v", got, test.code)
		}
	}
	close(finish)
	<-done
	if first.Code != 503 {
		t.Fatal(first.Code)
	}
}
