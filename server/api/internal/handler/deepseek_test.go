package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"kanshan.local/api/internal/provider"
	"kanshan.local/api/internal/repository"
)

// Intercept the configured upstreams while exercising the real router and HTTP clients.
type upstreamFixture http.HandlerFunc

func (serve upstreamFixture) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Body != nil {
		defer r.Body.Close()
	}
	w := httptest.NewRecorder()
	serve(w, r)
	return w.Result(), nil
}

func TestDeepSeekPlanAndTeachingWithSearchSources(t *testing.T) {
	t.Setenv("DEEPSEEK_API_KEY", "deepseek-test-key")
	t.Setenv("DEEPSEEK_MODEL", "")
	t.Setenv("LLM_BASE_URL", "https://legacy.example/v1")
	t.Setenv("LLM_API_KEY", "legacy-test-key")
	t.Setenv("LLM_MODEL", "legacy-model")
	t.Setenv("ZHIHU_BASE_URL", "https://developer.zhihu.com")
	t.Setenv("ZHIHU_ACCESS_SECRET", "zhihu-test-key")

	const zhihuURL = "https://www.zhihu.com/question/123?utm_source=fixture"
	const webURL = "https://docs.example.org/photos/shutter"
	client := provider.FromEnv()
	client.HTTPClient = &http.Client{Transport: upstreamFixture(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Host == "developer.zhihu.com" {
			query := r.URL.Query()
			if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer zhihu-test-key" ||
				r.Header.Get("X-Request-Timestamp") == "" || query.Get("Query") != "快门 人会糊" {
				t.Fatalf("unexpected Zhihu search: %v", r.URL)
			}
			switch r.URL.Path {
			case "/api/v1/content/zhihu_search":
				if query.Get("Count") != "10" {
					t.Fatalf("wrong Zhihu search limit: %v", r.URL)
				}
				fmt.Fprintf(w, `{"Code":0,"Data":{"Items":[{"Title":"夜景拍摄","ContentText":"快门控制曝光时间","Url":%q}]}}`, zhihuURL)
			case "/api/v1/content/global_search":
				fmt.Fprintf(w, `{"Code":0,"Data":{"Items":[{"Title":"重复的夜景拍摄","ContentText":"重复的摘要","Url":"https://www.zhihu.com/question/123?utm_source=global"},{"Title":"曝光指南","ContentText":"使用较短的曝光时间","Url":%q}]}}`, webURL)
			default:
				t.Fatalf("unexpected Zhihu search path: %s", r.URL.Path)
			}
			return
		}
		if r.Method != http.MethodPost || r.URL.String() != "https://api.deepseek.com/chat/completions" ||
			r.Header.Get("Authorization") != "Bearer deepseek-test-key" {
			t.Fatal("unexpected DeepSeek destination or credential")
		}
		var body struct {
			Model          string
			Messages       []provider.Turn
			Stream         bool
			Thinking       struct{ Type string }
			ResponseFormat *struct{ Type string } `json:"response_format"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Model != "deepseek-flash" || body.Thinking.Type != "disabled" {
			t.Fatal("invalid DeepSeek request")
		}
		if !body.Stream {
			if body.ResponseFormat == nil || body.ResponseFormat.Type != "json_object" || len(body.Messages) != 2 || !strings.Contains(body.Messages[0].Content, "JSON") {
				t.Fatal("missing planning prompt or JSON mode")
			}
			plan := `{"steps":[{"title":"快门","description":"比较两张照片"},{"title":"实践","description":"拍摄走动的人"},{"title":"复习","description":"解释拍摄结果"}]}`
			fmt.Fprintf(w, `{"choices":[{"message":{"content":%q},"finish_reason":"stop"}]}`, plan)
			return
		}
		if body.ResponseFormat != nil || r.Header.Get("Accept") != "text/event-stream" || len(body.Messages) < 3 {
			t.Fatal("missing teaching context or incorrect streaming mode")
		}
		for _, value := range []string{"快门控制曝光时间", "使用较短的曝光时间", "www.zhihu.com", "docs.example.org"} {
			if !strings.Contains(body.Messages[1].Content, value) {
				t.Fatalf("missing %q in the teaching context: %s", value, body.Messages[1].Content)
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"choices":[{"delta":{"reasoning_content":"internal-only"}}]}

data: {"choices":[{"delta":{"content":"观察移动的人，"}}]}

data: {"choices":[{"delta":{"content":"画面会怎样？"},"finish_reason":"stop"}]}

data: [DONE]

`)
	})}

	db, err := repository.OpenSQLite(t.Context(), filepath.Join(t.TempDir(), "learning.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	router := NewRouter(db, client)
	session := callLearning(t, router, "POST", "/session", nil, "", "", 200).Result().Cookies()[0]
	goal := payload[repository.Goal](t, callLearning(t, router, "POST", "/goals", session, `{"title":"学习夜景摄影"}`, "plan", 201))
	if len(goal.Steps) != 3 || goal.Steps[0].Title != "快门" {
		t.Fatal("learning plan was not saved")
	}
	path := "/conversations/" + goal.ConversationID + "/messages"
	stream := callLearning(t, router, "POST", path, session, `{"content":"为什么人会糊？"}`, "lesson", 200).Body.String()
	if strings.Count(stream, "event: delta") != 2 || !strings.Contains(stream, "event: done") || strings.Contains(stream, "internal-only") ||
		!strings.Contains(stream, zhihuURL) || !strings.Contains(stream, webURL) || strings.Contains(stream, "重复的夜景拍摄") {
		t.Fatal("incomplete teaching stream or reasoning exposed")
	}
	messages := payload[[]repository.ChatMessage](t, callLearning(t, router, "GET", path, session, "", "", 200))
	if len(messages) != 2 || messages[1].Content != "观察移动的人，画面会怎样？" || len(messages[1].Sources) != 2 {
		t.Fatalf("teaching reply and its sources were not saved: %+v", messages)
	}
	for i, expected := range []string{zhihuURL, webURL} {
		if source := messages[1].Sources[i]; source.URL != expected || source.Provider != "zhihu" {
			t.Fatalf("source lost publisher or retrieval provider: %+v", source)
		}
	}
}
