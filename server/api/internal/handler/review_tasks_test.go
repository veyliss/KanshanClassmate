package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"kanshan.local/api/internal/provider"
	"kanshan.local/api/internal/repository"
)

type reviewRoundTrip func(*http.Request) (*http.Response, error)

func (f reviewRoundTrip) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

const completedReviewReply = "data: {\"choices\":[{\"delta\":{\"content\":\"先观察一个具体的例子，再试着解释执行顺序。\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"

type reviewFixture struct {
	router       http.Handler
	owner, other *http.Cookie
	goal         *repository.Goal
}

func newReviewFixture(t *testing.T, respond reviewRoundTrip) *reviewFixture {
	t.Helper()
	db, err := repository.OpenSQLite(t.Context(), filepath.Join(t.TempDir(), "review.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if respond == nil {
		respond = func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(completedReviewReply))}, nil
		}
	}
	client := &provider.Client{
		BaseURL: "https://learning.example/v1", APIKey: "local-test", Model: "local-test",
		HTTPClient: &http.Client{Transport: reviewRoundTrip(func(request *http.Request) (*http.Response, error) {
			if request.Body != nil {
				defer request.Body.Close()
			}
			if request.URL.String() != "https://learning.example/v1/chat/completions" {
				return nil, errors.New("unexpected test upstream")
			}
			return respond(request)
		})},
	}
	router := NewRouter(db, client)
	session := callLearning(t, router, http.MethodPost, "/session", nil, "", "", http.StatusOK)
	ownerID := payload[map[string]string](t, session)["user_id"]
	goal, err := repository.CreateGoal(t.Context(), db, ownerID, "review-goal", "理解 Go 并发", []repository.Step{
		{Title: "Channel", Description: "解释发送与接收"},
		{Title: "Select", Description: "解释多个通道的选择"},
		{Title: "实践", Description: "写一个同步例子"},
	})
	if err != nil {
		t.Fatal(err)
	}
	other := callLearning(t, router, http.MethodPost, "/session", nil, "", "", http.StatusOK).Result().Cookies()[0]
	return &reviewFixture{router: router, owner: session.Result().Cookies()[0], other: other, goal: goal}
}

func (f *reviewFixture) chat(t *testing.T, key, step, input string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(map[string]string{"content": input, "step_id": step})
	if err != nil {
		t.Fatal(err)
	}
	return callLearning(t, f.router, http.MethodPost, "/conversations/"+f.goal.ConversationID+"/messages", f.owner, string(body), key, http.StatusOK)
}

func (f *reviewFixture) tasks(t *testing.T, cookie *http.Cookie) []repository.ReviewTask {
	t.Helper()
	return payload[[]repository.ReviewTask](t, callLearning(t, f.router, http.MethodGet, "/review-tasks", cookie, "", "", http.StatusOK))
}

func reviewResultBody(status string, revision int) string {
	body, _ := json.Marshal(struct {
		Status   string `json:"status"`
		Revision int    `json:"revision"`
	}{status, revision})
	return string(body)
}

func TestReviewTasksFollowCompletedTeachingThroughRouter(t *testing.T) {
	f := newReviewFixture(t, nil)
	for _, request := range []struct{ method, path, body string }{
		{http.MethodGet, "/review-tasks", ""},
		{http.MethodGet, "/review-tasks/missing", ""},
		{http.MethodPut, "/review-tasks/missing/result", `{}`},
	} {
		response := callLearning(t, f.router, request.method, request.path, nil, request.body, "", http.StatusUnauthorized)
		if response.Header().Get("Cache-Control") != "no-store" || payload[map[string]string](t, response)["code"] != "unauthorized" {
			t.Fatal("review routes bypassed session middleware")
		}
	}
	if tasks := f.tasks(t, f.owner); tasks == nil || len(tasks) != 0 {
		t.Fatalf("new learner should have no review tasks: %+v", tasks)
	}
	const difficulty = "我还是不理解"
	response := f.chat(t, "difficulty", f.goal.Steps[1].ID, difficulty)
	if !strings.Contains(response.Body.String(), "event: done") || strings.Contains(response.Body.String(), "event: error") {
		t.Fatalf("teaching did not complete: %s", response.Body.String())
	}
	tasks := f.tasks(t, f.owner)
	if len(tasks) != 1 {
		t.Fatalf("completed difficulty did not create one review task: %+v", tasks)
	}
	task := tasks[0]
	if task.ID == "" || task.GoalID != f.goal.ID || task.GoalTitle != f.goal.Title || task.StepID != f.goal.Steps[1].ID || task.StepTitle != "Select" ||
		task.Focus != difficulty || task.Status != "pending" || task.Revision != 1 || task.ReviewedAt != nil {
		t.Fatalf("review did not use the taught stage: %+v", task)
	}
	memories := payload[[]repository.Memory](t, callLearning(t, f.router, http.MethodGet, "/memories", f.owner, "", "", http.StatusOK))
	if len(memories) != 1 || memories[0].ID != task.ID || memories[0].Kind != "learning" || memories[0].Content != "复习「Select」："+difficulty {
		t.Fatalf("review is not linked to its learning memory: %+v", memories)
	}
	path := "/review-tasks/" + task.ID
	detailResponse := callLearning(t, f.router, http.MethodGet, path, f.owner, "", "", http.StatusOK)
	if !reflect.DeepEqual(payload[repository.ReviewTask](t, detailResponse), task) || !strings.Contains(detailResponse.Body.String(), `"reviewed_at":null`) {
		t.Fatal("detail lost the pending review or null timestamp")
	}
	for _, path := range []string{path, "/review-tasks/missing"} {
		callLearning(t, f.router, http.MethodGet, path, f.other, "", "", http.StatusNotFound)
		callLearning(t, f.router, http.MethodPut, path+"/result", f.other, reviewResultBody("mastered", 1), "", http.StatusNotFound)
	}
	if foreign := f.tasks(t, f.other); foreign == nil || len(foreign) != 0 {
		t.Fatalf("foreign learner saw review tasks: %+v", foreign)
	}
	before := payload[repository.Home](t, callLearning(t, f.router, http.MethodGet, "/home", f.owner, "", "", http.StatusOK))
	setResult := func(status string, revision int) repository.ReviewTask {
		t.Helper()
		return payload[repository.ReviewTask](t, callLearning(t, f.router, http.MethodPut, path+"/result", f.owner, reviewResultBody(status, revision), "", http.StatusOK))
	}
	practicing := setResult("needs_practice", task.Revision)
	if practicing.Status != "needs_practice" || practicing.Revision != task.Revision+1 || practicing.ReviewedAt == nil {
		t.Fatalf("result was not recorded: %+v", practicing)
	}
	if _, err := time.Parse(time.RFC3339, *practicing.ReviewedAt); err != nil || !strings.HasSuffix(*practicing.ReviewedAt, "Z") {
		t.Fatalf("review timestamp is not UTC ISO: %s", *practicing.ReviewedAt)
	}
	if replay := setResult("needs_practice", task.Revision); !reflect.DeepEqual(replay, practicing) {
		t.Fatalf("identical retry changed version or timestamp: %+v vs %+v", replay, practicing)
	}
	conflict := callLearning(t, f.router, http.MethodPut, path+"/result", f.owner, reviewResultBody("mastered", task.Revision), "", http.StatusConflict)
	if payload[map[string]string](t, conflict)["code"] != "review_conflict" {
		t.Fatal("stale revision did not return the review conflict error")
	}
	mastered := setResult("mastered", practicing.Revision)
	if mastered.Status != "mastered" || mastered.Revision != practicing.Revision+1 {
		t.Fatalf("mastery result was not recorded: %+v", mastered)
	}
	if unchanged := setResult("mastered", mastered.Revision); !reflect.DeepEqual(unchanged, mastered) {
		t.Fatal("resubmitting current status changed its version or time")
	}
	callLearning(t, f.router, http.MethodPut, path+"/result", f.owner, reviewResultBody("needs_practice", practicing.Revision), "", http.StatusConflict)
	if items := f.tasks(t, f.owner); len(items) != 1 || !reflect.DeepEqual(items[0], mastered) {
		t.Fatalf("mastered review disappeared from list: %+v", items)
	}
	after := payload[repository.Home](t, callLearning(t, f.router, http.MethodGet, "/home", f.owner, "", "", http.StatusOK))
	if !reflect.DeepEqual(before, after) || after.TotalXP != 0 || after.Goals[0].Steps[1].Completed {
		t.Fatalf("review result altered learning completion or XP: %+v", after)
	}
	completionPath := "/goals/" + f.goal.ID + "/steps/" + f.goal.Steps[1].ID + "/completion"
	completion := payload[repository.Completion](t, callLearning(t, f.router, http.MethodPut, completionPath, f.owner, "", "", http.StatusOK))
	if completion.XPAwarded != 10 {
		t.Fatal("stage completion did not award its normal XP")
	}
	if review := payload[repository.ReviewTask](t, callLearning(t, f.router, http.MethodGet, path, f.owner, "", "", http.StatusOK)); !reflect.DeepEqual(review, mastered) {
		t.Fatalf("stage completion changed review result: %+v", review)
	}
}

func TestReviewTasksIgnoreFailedOrCanceledTeachingThroughRouter(t *testing.T) {
	for _, canceled := range []bool{false, true} {
		name := "failed"
		if canceled {
			name = "canceled"
		}
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			f := newReviewFixture(t, func(request *http.Request) (*http.Response, error) {
				if canceled {
					cancel()
					return nil, request.Context().Err()
				}
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader("data: {\"choices\":[{\"delta\":{\"content\":\"未完成的例子\"}}]}\n\n"))}, nil
			})
			path := "/conversations/" + f.goal.ConversationID + "/messages"
			body, _ := json.Marshal(map[string]string{"content": "我还是不理解", "step_id": f.goal.Steps[1].ID})
			request := httptest.NewRequest(http.MethodPost, "/api/v1"+path, strings.NewReader(string(body))).WithContext(ctx)
			request.AddCookie(f.owner)
			request.Header.Set("Idempotency-Key", name)
			response := httptest.NewRecorder()
			f.router.ServeHTTP(response, request)
			if strings.Contains(response.Body.String(), "event: done") {
				t.Fatal("interrupted teaching was marked done")
			}
			messages := payload[[]repository.ChatMessage](t, callLearning(t, f.router, http.MethodGet, path, f.owner, "", "", http.StatusOK))
			if len(messages) != 2 || messages[1].Status != "failed" {
				t.Fatalf("interrupted reply was not finalized: %+v", messages)
			}
			if tasks := f.tasks(t, f.owner); tasks == nil || len(tasks) != 0 {
				t.Fatalf("interrupted teaching created a review: %+v", tasks)
			}
		})
	}
}

func TestReviewResultRejectsInvalidJSON(t *testing.T) {
	f := newReviewFixture(t, nil)
	for _, body := range []string{
		``, `{`, `{}`, `null`, `[]`, `{"status":"mastered"}`, `{"revision":1}`,
		`{"status":"pending","revision":1}`, `{"status":"MASTERED","revision":1}`, `{"status":null,"revision":1}`,
		`{"status":"mastered","revision":0}`, `{"status":"mastered","revision":-1}`, `{"status":"mastered","revision":null}`,
		`{"status":"mastered","revision":"1"}`, `{"status":"mastered","revision":1.5}`, `{"status":"mastered","revision":9223372036854775808}`,
		`{"status":"mastered","revision":1,"user_id":"other"}`, `{"status":"mastered","revision":1} {}`,
		`{"status":"mastered","revision":1} trailing`, `{"status":"` + strings.Repeat("x", 16<<10) + `","revision":1}`,
	} {
		response := callLearning(t, f.router, http.MethodPut, "/review-tasks/missing/result", f.owner, body, "", http.StatusBadRequest)
		if payload[map[string]string](t, response)["code"] != "invalid_request" {
			t.Fatal("invalid review JSON did not use shared validation error")
		}
	}
}
