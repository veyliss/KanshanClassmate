package provider

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"
)

type pathModelTransport func(*http.Request) (*http.Response, error)

func (f pathModelTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	defer request.Body.Close()
	return f(request)
}

func pathModelClient(serve pathModelTransport) *Client {
	return &Client{BaseURL: "https://api.deepseek.com", APIKey: "local-test", Model: "deepseek-flash", HTTPClient: &http.Client{Transport: serve}}
}

func pathModelResponse(content, finish string) *http.Response {
	data, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": content}, "finish_reason": finish}}})
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(string(data)))}
}

func pathInput(completed int) PathAdjustmentInput {
	input := PathAdjustmentInput{GoalTitle: "学习 Go", Feedback: "想先看更多实际例子"}
	for i := range 5 {
		input.Steps = append(input.Steps, PathAdjustmentStage{ID: fmt.Sprint("s", i), Title: "阶段", Description: "练习任务", Completed: i < completed})
	}
	return input
}

func pathPlanContent(reason string, count int) string {
	plan := PathAdjustmentPlan{Reason: reason, Steps: []Step{}}
	for range count {
		plan.Steps = append(plan.Steps, Step{Title: "新阶段", Description: "解释并完成一个小练习"})
	}
	data, _ := json.Marshal(plan)
	return string(data)
}

func TestAdjustPathUsesJSONModeAndBoundedReviewContext(t *testing.T) {
	input := pathInput(2)
	input.ReviewPoints = append(input.ReviewPoints, PathReviewPoint{StepID: "foreign", Focus: "其他路径的困难"})
	for range 20 {
		input.ReviewPoints = append(input.ReviewPoints, PathReviewPoint{StepID: "s2", Focus: strings.Repeat("例", 1000)})
	}
	client := pathModelClient(func(request *http.Request) (*http.Response, error) {
		var body struct {
			Stream         bool
			Messages       []Turn
			ResponseFormat struct{ Type string } `json:"response_format"`
			Thinking       struct{ Type string }
		}
		if request.URL.String() != "https://api.deepseek.com/chat/completions" || request.Header.Get("Accept") != "application/json" || json.NewDecoder(request.Body).Decode(&body) != nil || body.Stream || body.ResponseFormat.Type != "json_object" || body.Thinking.Type != "disabled" || len(body.Messages) != 2 {
			t.Fatal("adjustment did not reuse the non-streaming JSON request contract")
		}
		var context PathAdjustmentInput
		if err := json.Unmarshal([]byte(body.Messages[1].Content), &context); err != nil {
			t.Fatal(err)
		}
		if context.Feedback != input.Feedback || context.GoalTitle != input.GoalTitle || len(context.Steps) != 5 || !context.Steps[0].Completed || context.Steps[2].Completed || len(context.ReviewPoints) != 12 {
			t.Fatalf("model context lost feedback, progress or review bounds: %+v", context)
		}
		for _, point := range context.ReviewPoints {
			if point.StepID != "s2" || utf8.RuneCountInString(point.Focus) != 800 {
				t.Fatal("unrelated or oversized review focus reached the model")
			}
		}
		return pathModelResponse(`{"reason":" 先拆小练习 ","steps":[{"title":" 例子 ","description":" 解释例子 "}]}`, "stop"), nil
	})
	plan, err := client.AdjustPath(t.Context(), input)
	if err != nil || plan.Reason != "先拆小练习" || len(plan.Steps) != 1 || plan.Steps[0].Title != "例子" || plan.Steps[0].Description != "解释例子" {
		t.Fatalf("valid adjustment was not normalized: %+v %v", plan, err)
	}
}

func TestAdjustPathCountsPreservedStagesAndAcceptsLegacyPaths(t *testing.T) {
	for _, test := range []struct {
		completed, remaining int
		valid                bool
	}{
		{0, 2, false}, {0, 3, true}, {0, 5, true}, {0, 6, false},
		{1, 1, false}, {1, 2, true}, {1, 4, true}, {1, 5, false},
		{2, 0, false}, {2, 1, true}, {2, 3, true}, {2, 4, false},
		{3, 1, true}, {3, 2, true}, {3, 3, false}, {4, 1, true}, {4, 2, false},
	} {
		t.Run(fmt.Sprintf("completed=%d/new=%d", test.completed, test.remaining), func(t *testing.T) {
			client := pathModelClient(func(*http.Request) (*http.Response, error) {
				return pathModelResponse(pathPlanContent("调整练习顺序", test.remaining), "stop"), nil
			})
			_, err := client.AdjustPath(t.Context(), pathInput(test.completed))
			if (err == nil) != test.valid {
				t.Fatalf("unexpected stage count acceptance: %v", err)
			}
		})
	}
	for _, count := range []int{1, 2} {
		input := pathInput(0)
		input.Steps = input.Steps[:count]
		input.Steps[0].Description = ""
		client := pathModelClient(func(*http.Request) (*http.Response, error) {
			return pathModelResponse(pathPlanContent("补全旧学习路径", 3), "stop"), nil
		})
		if plan, err := client.AdjustPath(t.Context(), input); err != nil || len(plan.Steps) != 3 {
			t.Fatalf("legacy %d-stage path was rejected: %v", count, err)
		}
	}
}

func TestAdjustPathRejectsMalformedOrIncompleteModelOutput(t *testing.T) {
	for _, test := range []struct{ name, content, finish string }{
		{"missing reason", `{"steps":[{"title":"练习","description":"任务"}]}`, "stop"},
		{"blank reason", pathPlanContent(" \n\t", 1), "stop"},
		{"oversized reason", pathPlanContent(strings.Repeat("字", 501), 1), "stop"},
		{"missing steps", `{"reason":"调整"}`, "stop"},
		{"null steps", `{"reason":"调整","steps":null}`, "stop"},
		{"wrong steps level", `{"reason":"调整","steps":{"title":"练习","description":"任务"}}`, "stop"},
		{"unknown root field", `{"reason":"调整","steps":[{"title":"练习","description":"任务"}],"other":1}`, "stop"},
		{"unknown stage field", `{"reason":"调整","steps":[{"title":"练习","description":"任务","id":"old"}]}`, "stop"},
		{"blank title", `{"reason":"调整","steps":[{"title":" ","description":"任务"}]}`, "stop"},
		{"oversized title", `{"reason":"调整","steps":[{"title":"` + strings.Repeat("字", 161) + `","description":"任务"}]}`, "stop"},
		{"empty task", `{"reason":"调整","steps":[{"title":"练习","description":""}]}`, "stop"},
		{"oversized task", `{"reason":"调整","steps":[{"title":"练习","description":"` + strings.Repeat("字", 1201) + `"}]}`, "stop"},
		{"null stage", `{"reason":"调整","steps":[null]}`, "stop"},
		{"null root", `null`, "stop"}, {"array root", `[]`, "stop"},
		{"trailing JSON", pathPlanContent("调整", 1) + `{}`, "stop"},
		{"markdown wrapper", "```json\n" + pathPlanContent("调整", 1) + "\n```", "stop"},
		{"truncated generation", pathPlanContent("调整", 1), "length"},
	} {
		t.Run(test.name, func(t *testing.T) {
			client := pathModelClient(func(*http.Request) (*http.Response, error) {
				return pathModelResponse(test.content, test.finish), nil
			})
			plan, err := client.AdjustPath(t.Context(), pathInput(2))
			var problem *Error
			if !errors.As(err, &problem) || problem.Code != "model_invalid_response" || plan.Reason != "" || len(plan.Steps) != 0 {
				t.Fatalf("invalid model output escaped validation: %+v %v", plan, err)
			}
		})
	}
}

func TestAdjustPathRejectsAmbiguousEnvelopeAndAcceptsUnicodeLimits(t *testing.T) {
	content := pathPlanContent("调整", 1)
	choice := map[string]any{"message": map[string]string{"content": content}, "finish_reason": "stop"}
	ambiguous, _ := json.Marshal(map[string]any{"choices": []any{choice, choice}})
	for _, body := range []string{`{}`, `{"choices":null}`, string(ambiguous), `{"choices":[]} {}`} {
		client := pathModelClient(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
		})
		if _, err := client.AdjustPath(t.Context(), pathInput(2)); err == nil {
			t.Fatal("incomplete, ambiguous or trailing response envelope was accepted")
		}
	}
	limit := PathAdjustmentPlan{Reason: strings.Repeat("因", 500), Steps: []Step{{Title: strings.Repeat("题", 160), Description: strings.Repeat("例", 1200)}}}
	data, _ := json.Marshal(limit)
	client := pathModelClient(func(*http.Request) (*http.Response, error) {
		return pathModelResponse(string(data), "stop"), nil
	})
	if _, err := client.AdjustPath(t.Context(), pathInput(2)); err != nil {
		t.Fatalf("valid Unicode field limits were rejected: %v", err)
	}
}
