package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"kanshan.local/api/internal/provider"
	"kanshan.local/api/internal/repository"
)

type adjustmentTransport func(*http.Request) (*http.Response, error)

func (f adjustmentTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	defer request.Body.Close()
	return f(request)
}

type pathFixture struct {
	db           *sql.DB
	router       http.Handler
	ownerID      string
	owner, other *http.Cookie
	goal         *repository.Goal
	calls        atomic.Int32
}

func adjustmentModelResponse(reason string, count int) *http.Response {
	steps := []provider.Step{}
	for range count {
		steps = append(steps, provider.Step{Title: "新的小练习", Description: "用具体例子解释一个知识点"})
	}
	return pathModelResponse(provider.PathAdjustmentPlan{Reason: reason, Steps: steps})
}

func pathModelResponse(plan any) *http.Response {
	content, _ := json.Marshal(plan)
	body, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": string(content)}, "finish_reason": "stop"}}})
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(string(body)))}
}

func newPathFixture(t *testing.T, respond adjustmentTransport) *pathFixture {
	t.Helper()
	db, err := repository.OpenSQLite(t.Context(), filepath.Join(t.TempDir(), "paths.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	f := &pathFixture{db: db}
	if respond == nil {
		respond = func(*http.Request) (*http.Response, error) {
			return adjustmentModelResponse("根据反馈增加具体练习", 2), nil
		}
	}
	client := &provider.Client{BaseURL: "https://path-model.example/v1", APIKey: "local-test", Model: "local-test", HTTPClient: &http.Client{Transport: adjustmentTransport(func(request *http.Request) (*http.Response, error) {
		f.calls.Add(1)
		if request.URL.String() != "https://path-model.example/v1/chat/completions" {
			t.Fatal("unexpected local model destination")
		}
		return respond(request)
	})}}
	f.router = NewRouter(db, client)
	session := callLearning(t, f.router, http.MethodPost, "/session", nil, "", "", http.StatusOK)
	f.ownerID, f.owner = payload[map[string]string](t, session)["user_id"], session.Result().Cookies()[0]
	f.other = callLearning(t, f.router, http.MethodPost, "/session", nil, "", "", http.StatusOK).Result().Cookies()[0]
	f.goal, err = repository.CreateGoal(t.Context(), db, f.ownerID, "path", "理解 Go 并发", []repository.Step{
		{Title: "Channel", Description: "解释发送与接收"}, {Title: "Select", Description: "解释多个通道的选择"}, {Title: "实践", Description: "写一个例子"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func adjustmentBody(feedback string, version int) string {
	body, _ := json.Marshal(map[string]any{"feedback": feedback, "expected_version": version})
	return string(body)
}

func (f *pathFixture) versions(t *testing.T) []repository.PathVersion {
	t.Helper()
	return payload[struct {
		Versions []repository.PathVersion `json:"versions"`
	}](t, callLearning(t, f.router, http.MethodGet, "/goals/"+f.goal.ID+"/path-versions", f.owner, "", "", http.StatusOK)).Versions
}

func (f *pathFixture) home(t *testing.T) repository.Home {
	t.Helper()
	return payload[repository.Home](t, callLearning(t, f.router, http.MethodGet, "/home", f.owner, "", "", http.StatusOK))
}

func TestPlanningAndAdjustmentUseFlexibleStageCountsThroughRouter(t *testing.T) {
	const (
		shortGoal = "比较无缓冲和有缓冲的 Go Channel"
		longGoal  = "系统学习 Go 并发并完成项目，请拆成八个阶段"
		feedback  = "剩余学习拆成九个阶段"
	)
	var long repository.Goal
	f := newPathFixture(t, func(request *http.Request) (*http.Response, error) {
		var body struct {
			Messages       []provider.Turn
			Stream         bool
			ResponseFormat struct{ Type string } `json:"response_format"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil || body.Stream || body.ResponseFormat.Type != "json_object" || len(body.Messages) != 2 || body.Messages[0].Role != "system" || body.Messages[1].Role != "user" {
			t.Fatal("expected a non-streaming JSON model request with system and user messages")
		}
		userMessage := body.Messages[1].Content
		if userMessage == shortGoal || userMessage == longGoal {
			count := 1
			if userMessage == longGoal {
				count = 8
			}
			steps := make([]provider.Step, count)
			for i := range steps {
				steps[i] = provider.Step{Title: fmt.Sprintf("学习成果 %d", i+1), Description: "写下解释并运行例子"}
			}
			return pathModelResponse(map[string][]provider.Step{"steps": steps}), nil
		}
		var input provider.PathAdjustmentInput
		if json.Unmarshal([]byte(userMessage), &input) != nil || input.GoalTitle != longGoal || input.Feedback != feedback || len(input.Steps) != 8 {
			t.Fatalf("unexpected adjustment context: %+v", input)
		}
		for i, stage := range input.Steps {
			want := provider.PathAdjustmentStage{ID: long.Steps[i].ID, Title: long.Steps[i].Title, Description: long.Steps[i].Description, Completed: i == 0}
			if stage != want {
				t.Fatalf("adjustment stage %d = %+v, want %+v", i, stage, want)
			}
		}
		if prompt := body.Messages[0].Content; !strings.Contains(prompt, "已完成的1个阶段由服务端原样保留") || !strings.Contains(prompt, "明确指定剩余阶段数") {
			t.Fatal("adjustment prompt lost progress or flexible stage count guidance")
		}
		return adjustmentModelResponse("扩展剩余项目练习", 9), nil
	})
	create := func(title, key string) repository.Goal {
		t.Helper()
		return payload[repository.Goal](t, callLearning(t, f.router, http.MethodPost, "/goals", f.owner, fmt.Sprintf(`{"title":%q}`, title), key, http.StatusCreated))
	}
	short, long := create(shortGoal, "short-goal"), create(longGoal, "long-goal")
	if len(short.Steps) != 1 || len(long.Steps) != 8 || long.Steps[7].Title != "学习成果 8" || !reflect.DeepEqual(create(longGoal, "long-goal"), long) {
		t.Fatalf("goal creation or replay lost generated stages: short=%+v long=%+v", short, long)
	}
	f.goal = &long
	base := "/goals/" + long.ID
	completionPath := base + "/steps/" + long.Steps[0].ID + "/completion"
	completion := payload[repository.Completion](t, callLearning(t, f.router, http.MethodPut, completionPath, f.owner, "", "", http.StatusOK))
	initial := f.versions(t)
	draft := payload[repository.PathAdjustment](t, callLearning(t, f.router, http.MethodPost, base+"/path-adjustments", f.owner, adjustmentBody(feedback, 1), "", http.StatusCreated))
	if len(draft.KeptSteps) != 1 || draft.KeptSteps[0].ID != long.Steps[0].ID || len(draft.ReplacementSteps) != 9 {
		t.Fatalf("unexpected adjustment draft: %+v", draft)
	}
	for range 2 {
		confirmed := payload[map[string]int](t, callLearning(t, f.router, http.MethodPut, base+"/path-adjustments/"+draft.ID+"/confirm", f.owner, "", "", http.StatusOK))
		if confirmed["path_version"] != 2 {
			t.Fatalf("unexpected confirmation version: %+v", confirmed)
		}
	}
	history := f.versions(t)
	if len(history) != 2 || len(history[0].Steps) != 10 || history[0].Steps[0] != draft.KeptSteps[0] || !reflect.DeepEqual(history[1:], initial) {
		t.Fatalf("adjusted path lost the completed stage or prior version: %+v", history)
	}
	replay := payload[repository.Completion](t, callLearning(t, f.router, http.MethodPut, completionPath, f.owner, "", "", http.StatusOK))
	if replay != completion || f.home(t).TotalXP != 10 || f.calls.Load() != 3 {
		t.Fatal("replaying goal creation, confirmation or completion had unexpected side effects")
	}
}

func TestPathAdjustmentsPreserveCompletedProgressThroughRouter(t *testing.T) {
	var f *pathFixture
	f = newPathFixture(t, func(request *http.Request) (*http.Response, error) {
		var body struct {
			Messages       []provider.Turn
			Stream         bool
			ResponseFormat struct{ Type string } `json:"response_format"`
		}
		if json.NewDecoder(request.Body).Decode(&body) != nil || body.Stream || body.ResponseFormat.Type != "json_object" || len(body.Messages) != 2 {
			t.Fatal("adjustment did not use non-streaming JSON mode")
		}
		var input provider.PathAdjustmentInput
		if json.Unmarshal([]byte(body.Messages[1].Content), &input) != nil || input.Feedback != "先多做一些小例子" || len(input.Steps) != 3 || !input.Steps[0].Completed || input.Steps[1].Completed || len(input.ReviewPoints) != 1 || input.ReviewPoints[0].StepID != f.goal.Steps[1].ID || input.ReviewPoints[0].Focus != "我不太懂" || strings.Contains(body.Messages[1].Content, "另一个目标的困难") {
			t.Fatalf("model context lost current progress or crossed goals: %+v", input)
		}
		return adjustmentModelResponse("根据反馈增加具体练习", 2), nil
	})
	base := "/goals/" + f.goal.ID
	for _, request := range []struct{ method, path, body string }{
		{http.MethodGet, base + "/path-versions", ""},
		{http.MethodPost, base + "/path-adjustments", `{}`},
		{http.MethodPut, base + "/path-adjustments/missing/confirm", ""},
	} {
		response := callLearning(t, f.router, request.method, request.path, nil, request.body, "", http.StatusUnauthorized)
		if response.Header().Get("Cache-Control") != "no-store" || payload[map[string]string](t, response)["code"] != "unauthorized" {
			t.Fatal("path adjustment bypassed session middleware")
		}
	}
	initial := f.versions(t)
	if len(initial) != 1 || initial[0].Version != 1 || f.goal.PathVersion != 1 {
		t.Fatalf("initial path version missing: %+v", initial)
	}
	for _, cookie := range []*http.Cookie{f.owner, f.other} {
		callLearning(t, f.router, http.MethodGet, "/goals/missing/path-versions", cookie, "", "", http.StatusNotFound)
	}
	callLearning(t, f.router, http.MethodGet, base+"/path-versions", f.other, "", "", http.StatusNotFound)
	callLearning(t, f.router, http.MethodPost, base+"/path-adjustments", f.other, adjustmentBody("调整练习", 1), "", http.StatusNotFound)
	callLearning(t, f.router, http.MethodPost, "/goals/missing/path-adjustments", f.owner, adjustmentBody("调整练习", 1), "", http.StatusNotFound)
	changed := callLearning(t, f.router, http.MethodPost, base+"/path-adjustments", f.owner, adjustmentBody("调整练习", 2), "", http.StatusConflict)
	if payload[map[string]string](t, changed)["code"] != "path_changed" || f.calls.Load() != 0 {
		t.Fatal("missing, foreign or stale goal called the model")
	}
	completePath := base + "/steps/" + f.goal.Steps[0].ID + "/completion"
	completion := payload[repository.Completion](t, callLearning(t, f.router, http.MethodPut, completePath, f.owner, "", "", http.StatusOK))
	remember := func(goal *repository.Goal, key, focus string) {
		t.Helper()
		round, err := repository.StartReply(t.Context(), f.db, f.ownerID, goal.ConversationID, key, focus, goal.Steps[1].ID)
		if err != nil {
			t.Fatal(err)
		}
		round.Reply.Content, round.Reply.Status, round.Reply.State = "用一个例子解释", "completed", "idle"
		if err := repository.FinishReply(t.Context(), f.db, f.ownerID, round.Reply, &repository.ChatMemory{Kind: "learning", Content: "复习「" + goal.Steps[1].Title + "」：" + focus}); err != nil {
			t.Fatal(err)
		}
	}
	remember(f.goal, "difficulty", "我不太懂")
	otherGoal, err := repository.CreateGoal(t.Context(), f.db, f.ownerID, "other-path", "另一个目标", []repository.Step{{Title: "基础", Description: "理解基础"}, {Title: "练习", Description: "完成练习"}, {Title: "检验", Description: "独立解释"}})
	if err != nil {
		t.Fatal(err)
	}
	remember(otherGoal, "other-difficulty", "另一个目标的困难")
	before := f.home(t)
	versionsBeforePreview := f.versions(t)
	create := func() repository.PathAdjustment {
		t.Helper()
		return payload[repository.PathAdjustment](t, callLearning(t, f.router, http.MethodPost, base+"/path-adjustments", f.owner, adjustmentBody("先多做一些小例子", 1), "", http.StatusCreated))
	}
	first, competing := create(), create()
	if first.ID == "" || first.BaseVersion != 1 || len(first.KeptSteps) != 1 || first.KeptSteps[0].ID != f.goal.Steps[0].ID || len(first.ReplacementSteps) != 2 || first.Reason == "" || first.Feedback != "先多做一些小例子" {
		t.Fatalf("invalid adjustment draft: %+v", first)
	}
	if !reflect.DeepEqual(f.home(t), before) || !reflect.DeepEqual(f.versions(t), versionsBeforePreview) {
		t.Fatal("preview changed active path, progress or versions")
	}
	confirmPath := base + "/path-adjustments/" + first.ID + "/confirm"
	callLearning(t, f.router, http.MethodPut, confirmPath, f.other, "", "", http.StatusNotFound)
	for range 2 {
		version := payload[map[string]int](t, callLearning(t, f.router, http.MethodPut, confirmPath, f.owner, "", "", http.StatusOK))["path_version"]
		if version != 2 {
			t.Fatalf("confirmation retry changed version: %d", version)
		}
	}
	stale := callLearning(t, f.router, http.MethodPut, base+"/path-adjustments/"+competing.ID+"/confirm", f.owner, "", "", http.StatusConflict)
	if payload[map[string]string](t, stale)["code"] != "path_changed" {
		t.Fatal("competing confirmation did not report path_changed")
	}
	after := f.home(t)
	var active repository.Goal
	for _, goal := range after.Goals {
		if goal.ID == f.goal.ID {
			active = goal
		}
	}
	if after.TotalXP != before.TotalXP || active.ConversationID != f.goal.ConversationID || active.PathVersion != 2 || len(active.Steps) != 3 || active.Steps[0].ID != f.goal.Steps[0].ID || !active.Steps[0].Completed || active.Steps[1].ID == f.goal.Steps[1].ID || active.Steps[1].Title != first.ReplacementSteps[0].Title {
		t.Fatalf("confirmation lost progress or reused replaced IDs: %+v", after)
	}
	versions := f.versions(t)
	if len(versions) != 2 || versions[0].Version != 2 || versions[1].Version != 1 || versions[0].Feedback != first.Feedback || versions[0].Reason != first.Reason || len(versions[0].Steps) != 3 || versions[0].Steps[0].ID != f.goal.Steps[0].ID {
		t.Fatalf("path history was not preserved in descending order: %+v", versions)
	}
	if replay := payload[repository.Completion](t, callLearning(t, f.router, http.MethodPut, completePath, f.owner, "", "", http.StatusOK)); replay != completion {
		t.Fatal("retained completed step lost its existing record")
	}
	removed := callLearning(t, f.router, http.MethodPut, base+"/steps/"+f.goal.Steps[1].ID+"/completion", f.owner, "", "", http.StatusConflict)
	if payload[map[string]string](t, removed)["code"] != "path_changed" {
		t.Fatal("replaced stage completion did not report path_changed")
	}
	history := payload[[]repository.ChatMessage](t, callLearning(t, f.router, http.MethodGet, "/conversations/"+f.goal.ConversationID+"/messages", f.owner, "", "", http.StatusOK))
	if len(history) != 2 || history[1].StepID != f.goal.Steps[1].ID {
		t.Fatal("path replacement changed the original transcript")
	}
	if f.calls.Load() != 2 {
		t.Fatalf("reads or confirmations called the model: %d requests for two previews", f.calls.Load())
	}
}

func TestPathAdjustmentModelFailureAndConcurrentCompletionDoNotPublish(t *testing.T) {
	for _, invalid := range []bool{false, true} {
		f := newPathFixture(t, func(*http.Request) (*http.Response, error) {
			if invalid {
				return adjustmentModelResponse("", 3), nil
			}
			return &http.Response{StatusCode: http.StatusServiceUnavailable, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{}`))}, nil
		})
		before, versions := f.home(t), f.versions(t)
		response := callLearning(t, f.router, http.MethodPost, "/goals/"+f.goal.ID+"/path-adjustments", f.owner, adjustmentBody("想先练习", 1), "", http.StatusServiceUnavailable)
		if payload[map[string]string](t, response)["code"] == "" || !reflect.DeepEqual(before, f.home(t)) || !reflect.DeepEqual(versions, f.versions(t)) {
			t.Fatal("model failure changed the active path")
		}
	}
	var f *pathFixture
	f = newPathFixture(t, func(*http.Request) (*http.Response, error) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if _, err := repository.CompleteStep(ctx, f.db, f.ownerID, f.goal.ID, f.goal.Steps[0].ID); err != nil {
			t.Fatalf("model call held the database transaction: %v", err)
		}
		return adjustmentModelResponse("增加例子", 3), nil
	})
	response := callLearning(t, f.router, http.MethodPost, "/goals/"+f.goal.ID+"/path-adjustments", f.owner, adjustmentBody("想先练习", 1), "", http.StatusConflict)
	if payload[map[string]string](t, response)["code"] != "path_changed" || len(f.versions(t)) != 1 || f.home(t).TotalXP != 10 {
		t.Fatal("concurrent completion was overwritten by a generated plan")
	}
}

func TestPathAdjustmentValidatesInputAndSkipsUnavailableModel(t *testing.T) {
	f := newPathFixture(t, nil)
	base := "/goals/" + f.goal.ID
	for _, body := range []string{
		``, `{}`, `null`, `[]`, `{"feedback":"想练习"}`, `{"expected_version":1}`, `{"feedback":null,"expected_version":1}`,
		`{"feedback":" \n\t","expected_version":1}`, adjustmentBody(strings.Repeat("字", 801), 1),
		`{"feedback":"想练习","expected_version":0}`, `{"feedback":"想练习","expected_version":null}`,
		`{"feedback":"想练习","expected_version":1.5}`, `{"feedback":"想练习","expected_version":"1"}`,
		`{"feedback":"想练习","expected_version":1,"other":true}`, adjustmentBody("想练习", 1) + `{}`,
		`{"feedback":"` + strings.Repeat("x", 16<<10) + `","expected_version":1}`,
	} {
		callLearning(t, f.router, http.MethodPost, base+"/path-adjustments", f.owner, body, "", http.StatusBadRequest)
	}
	for _, body := range []string{`{}`, `null`, `[]`, `invalid`, strings.Repeat(" ", (16<<10)+1)} {
		callLearning(t, f.router, http.MethodPut, base+"/path-adjustments/missing/confirm", f.owner, body, "", http.StatusBadRequest)
	}
	callLearning(t, f.router, http.MethodPut, base+"/path-adjustments/missing/confirm", f.owner, "", "", http.StatusNotFound)
	for _, step := range f.goal.Steps {
		if _, err := repository.CompleteStep(t.Context(), f.db, f.ownerID, f.goal.ID, step.ID); err != nil {
			t.Fatal(err)
		}
	}
	unavailable := callLearning(t, f.router, http.MethodPost, base+"/path-adjustments", f.owner, adjustmentBody("想多做练习", 1), "", http.StatusConflict)
	if payload[map[string]string](t, unavailable)["code"] != "path_adjustment_unavailable" || f.calls.Load() != 0 {
		t.Fatal("invalid or unavailable adjustment called the model")
	}
}

func TestPathAdjustmentAcceptsOwnedLegacyPathsThroughRouter(t *testing.T) {
	for _, count := range []int{1, 2} {
		f := newPathFixture(t, func(*http.Request) (*http.Response, error) {
			return adjustmentModelResponse("补全旧路径中的练习", 3), nil
		})
		stages := []repository.Step{{Title: "基础"}, {Title: "练习"}}
		legacy, err := repository.CreateGoal(t.Context(), f.db, f.ownerID, "legacy-path", "学习旧目标", stages[:count])
		if err != nil {
			t.Fatal(err)
		}
		base := "/goals/" + legacy.ID
		draft := payload[repository.PathAdjustment](t, callLearning(t, f.router, http.MethodPost, base+"/path-adjustments", f.owner, adjustmentBody("希望增加小练习", 1), "", http.StatusCreated))
		if draft.KeptSteps == nil || len(draft.KeptSteps) != 0 || len(draft.ReplacementSteps) != 3 {
			t.Fatalf("legacy path did not produce a complete draft: %+v", draft)
		}
		result := payload[map[string]int](t, callLearning(t, f.router, http.MethodPut, base+"/path-adjustments/"+draft.ID+"/confirm", f.owner, "", "", http.StatusOK))
		if result["path_version"] != 2 {
			t.Fatalf("legacy path confirmation failed: %+v", result)
		}
		var updated repository.Goal
		for _, goal := range f.home(t).Goals {
			if goal.ID == legacy.ID {
				updated = goal
			}
		}
		if updated.ID == "" || len(updated.Steps) != 3 || updated.PathVersion != 2 {
			t.Fatalf("legacy path was not replaced with three valid stages: %+v", updated)
		}
	}
}
