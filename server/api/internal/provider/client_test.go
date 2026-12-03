package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDeepSeekModelOverrideAndLegacyConfig(t *testing.T) {
	t.Setenv("DEEPSEEK_API_KEY", "deepseek-key")
	t.Setenv("DEEPSEEK_MODEL", "deepseek-v4-pro")
	t.Setenv("LLM_BASE_URL", "https://legacy.example/v1")
	t.Setenv("LLM_API_KEY", "legacy-key")
	t.Setenv("LLM_MODEL", "legacy-model")
	if got := FromEnv(); got.Model != "deepseek-v4-pro" || got.BaseURL != "https://api.deepseek.com" || got.APIKey != "deepseek-key" {
		t.Fatal("DeepSeek configuration did not use the selected model and its own endpoint")
	}
	t.Setenv("DEEPSEEK_API_KEY", "")
	if got := FromEnv(); got.Model != "legacy-model" || got.BaseURL != "https://legacy.example/v1" || got.APIKey != "legacy-key" {
		t.Fatal("legacy LLM configuration changed")
	}
}

func TestPlanRejectsIncompleteOrOutOfRangeResponses(t *testing.T) {
	for _, test := range []struct {
		name, content, finish string
		ok                    bool
	}{
		{"valid", `{"steps":[{"title":"基础","description":"解释基本概念"},{"title":"实践","description":"完成小练习"},{"title":"检验","description":"独立实现"}]}`, "stop", true},
		{"too few stages", `{"steps":[{"title":"基础","description":"解释基本概念"}]}`, "stop", false},
		{"empty task", `{"steps":[{"title":"基础","description":""},{"title":"实践","description":"练习"},{"title":"检验","description":"实现"}]}`, "stop", false},
		{"truncated generation", `{"steps":[]}`, "length", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer test-key" {
					t.Error("unexpected model request")
				}
				json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": test.content}, "finish_reason": test.finish}}})
			}))
			defer server.Close()
			client := &Client{BaseURL: server.URL + "/v1", APIKey: "test-key", Model: "test-model"}
			steps, err := client.Plan(t.Context(), "学习Go")
			if (err == nil) != test.ok || (test.ok && len(steps) != 3) {
				t.Fatalf("unexpected plan result: %d stages, error %v", len(steps), err)
			}
		})
	}
}

func TestTeachRequiresSuccessfulStreamTermination(t *testing.T) {
	for _, terminal := range []string{
		"data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n",
		"",
		"data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"length\"}]}\n\ndata: [DONE]\n\n",
		"data: [DONE]\n\n",
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, ": heartbeat\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"我们一起学Channel\"}}]}\n\n"+terminal)
		}))
		client := &Client{BaseURL: server.URL, APIKey: "test-key", Model: "test-model"}
		var text strings.Builder
		err := client.Teach(context.Background(), []Turn{{Role: "user", Content: "Channel"}}, func(s string) error { _, err := text.WriteString(s); return err })
		server.Close()
		if text.String() != "我们一起学Channel" {
			t.Fatal("stream lost text")
		}
		if (err == nil) != strings.Contains(terminal, `"stop"`) {
			t.Fatalf("unexpected stream result %v", err)
		}
	}
}

func TestSearchKeepsOnlyVerifiedOriginalSources(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-secret" || r.Header.Get("X-Request-Timestamp") == "" || r.URL.Query().Get("Query") != "Go 并发" {
			t.Error("search authentication/query missing")
		}
		if r.URL.Path != "/api/v1/content/zhihu_search" || r.URL.Query().Get("Count") != "10" {
			t.Error("standalone Zhihu search must request ten results")
		}
		fmt.Fprint(w, `{"Code":0,"Data":{"Items":[
			{"Title":"<em>Channel</em>","ContentText":"<em>并发</em> &amp; 通信，i < n","Url":"https://www.zhihu.com/question/1?utm_source=openapi"},
			{"Title":"Repeat","Url":"https://www.zhihu.com/question/1?utm_source=openapi"},
			{"Title":"Wrong host","Url":"https://zhihu.com.example.org/q"},
			{"Title":"Wrong scheme","Url":"javascript:alert(1)"}
		]}}`)
	}))
	defer server.Close()
	client := &Client{ZhihuBaseURL: server.URL, ZhihuSecret: "test-secret"}
	sources, err := client.Search(t.Context(), "Go 并发")
	if err != nil || len(sources) != 1 {
		t.Fatalf("unexpected sources: %d, error %v", len(sources), err)
	}
	if sources[0].Title != "Channel" || sources[0].Excerpt != "并发 & 通信，i < n" || !strings.HasSuffix(sources[0].URL, "?utm_source=openapi") {
		t.Fatal("original source metadata lost")
	}
}

func TestSearchDistinguishesBusinessFailuresAndEmptyResults(t *testing.T) {
	for _, tc := range []struct{ body, code string }{
		{`{"Code":20001}`, "zhihu_auth_failed"},
		{`{"Code":30001}`, "zhihu_rate_limited"},
		{`{"Code":0,"Data":{}}`, "zhihu_invalid_response"},
		{`{"Code":0,"Data":{"Items":[]}}`, ""},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, tc.body) }))
		c := Client{ZhihuBaseURL: server.URL, ZhihuSecret: "local-test-key"}
		got, err := c.Search(t.Context(), "测试")
		server.Close()
		if tc.code == "" {
			if err != nil || got == nil || len(got) != 0 {
				t.Fatalf("unexpected empty result: %v %v", got, err)
			}
			continue
		}
		var problem *Error
		if !errors.As(err, &problem) || problem.Code != tc.code {
			t.Fatalf("response %s: expected %s, got %v", tc.body, tc.code, err)
		}
	}
}

func TestTeachPreservesConsumerError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"hello\"}}]}\n\n")
	}))
	defer server.Close()
	client := Client{BaseURL: server.URL, Model: "model", APIKey: "local-test-key"}
	stopped := errors.New("local consumer stopped")
	err := client.Teach(t.Context(), nil, func(string) error { return stopped })
	if !errors.Is(err, stopped) {
		t.Fatalf("lost consumer error: %v", err)
	}
}

func TestCustomClientDoesNotFollowAuthenticatedRedirect(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/moved" {
			t.Error("unexpected second request")
			return
		}
		http.Redirect(w, r, "/moved", http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	client := Client{BaseURL: server.URL, Model: "sample", APIKey: "local-test-key", HTTPClient: server.Client()}
	if _, err := client.Plan(t.Context(), "test"); err == nil {
		t.Fatal("redirect reported success")
	}
}

func TestDecodeRejectsExtraBytesBeyondLimit(t *testing.T) {
	var data map[string]any
	if err := decodeLimited(strings.NewReader("{}"+strings.Repeat(" ", 2<<20)+"{}"), &data); err == nil {
		t.Fatal("oversized JSON response accepted")
	}
}
