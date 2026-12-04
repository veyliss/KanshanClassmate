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
	"kanshan.local/api/internal/zhihu"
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
	t.Setenv("ZHIHU_TEACHING_KNOWLEDGE_BASES", `[{"id":"1001","name":"曝光专题","keywords":["摄影","快门"]},{"id":"2001","name":"其他专题","keywords":["Python"]}]`)

	const zhihuURL = "https://www.zhihu.com/question/123?utm_source=fixture"
	const webURL = "https://docs.example.org/photos/shutter"
	const knowledgeURL = "https://docs.example.org/photos/exposure-notes?utm_source=fixture#s1"
	client := provider.FromEnv()
	client.HTTPClient = &http.Client{Transport: upstreamFixture(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Host == "developer.zhihu.com" {
			if r.URL.Path == "/api/v1/knowledge/search" {
				var options zhihu.KnowledgeSearchOptions
				if err := json.NewDecoder(r.Body).Decode(&options); err != nil || r.Method != http.MethodPost ||
					r.Header.Get("Authorization") != "Bearer zhihu-test-key" || r.Header.Get("X-Request-Timestamp") == "" ||
					options.Query != "快门 人会糊" || options.Limit != 4 || len(options.RecallScopes) != 0 ||
					len(options.KnowledgeBaseIDs) != 1 || options.KnowledgeBaseIDs[0] != "1001" {
					t.Errorf("unexpected teaching knowledge search: %+v", options)
				}
				fmt.Fprintf(w, `{"Code":0,"Data":{"Items":[{"KnowledgeBaseID":"1001","DocName":"快门实验笔记","Content":["拍摄走动的人","比较两种快门设置"],"OriginUrl":%q}]}}`, knowledgeURL)
				return
			}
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
			if prompt := body.Messages[0].Content; !strings.Contains(prompt, "可独立检验的学习成果") || !strings.Contains(prompt, "短目标可以只有一个阶段") || !strings.Contains(prompt, "明确指定正整数的阶段数") {
				t.Fatal("missing stage count guidance for the planning model")
			}
			plan := `{"steps":[{"title":"快门","description":"比较两张照片"},{"title":"实践","description":"拍摄走动的人"},{"title":"复习","description":"解释拍摄结果"}]}`
			fmt.Fprintf(w, `{"choices":[{"message":{"content":%q},"finish_reason":"stop"}]}`, plan)
			return
		}
		if body.ResponseFormat != nil || r.Header.Get("Accept") != "text/event-stream" || len(body.Messages) < 3 {
			t.Fatal("missing teaching context or incorrect streaming mode")
		}
		for _, value := range []string{"快门控制曝光时间", "使用较短的曝光时间", "www.zhihu.com", "docs.example.org", `"citation":1,"title":"快门实验笔记"`, `"knowledge_base":"曝光专题"`, `拍摄走动的人\n\n比较两种快门设置`} {
			if !strings.Contains(body.Messages[1].Content, value) {
				t.Fatalf("missing %q in the teaching context: %s", value, body.Messages[1].Content)
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"choices":[{"delta":{"reasoning_content":"internal-only"}}]}

data: {"choices":[{"delta":{"content":"观察移动的人，"}}]}

data: {"choices":[{"delta":{"content":"试着比较两次曝光 [1]。"},"finish_reason":"stop"}]}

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
		!strings.Contains(stream, zhihuURL) || !strings.Contains(stream, webURL) || !strings.Contains(stream, knowledgeURL) ||
		!strings.Contains(stream, `"knowledge_base":"曝光专题"`) || strings.Contains(stream, "重复的夜景拍摄") {
		t.Fatal("incomplete teaching stream or reasoning exposed")
	}
	messages := payload[[]repository.ChatMessage](t, callLearning(t, router, "GET", path, session, "", "", 200))
	if len(messages) != 2 || messages[1].Content != "观察移动的人，试着比较两次曝光 [1]。" || len(messages[1].Sources) != 3 {
		t.Fatalf("teaching reply and its sources were not saved: %+v", messages)
	}
	for i, expected := range []string{knowledgeURL, zhihuURL, webURL} {
		if source := messages[1].Sources[i]; source.URL != expected || source.Provider != "zhihu" {
			t.Fatalf("source lost publisher or retrieval provider: %+v", source)
		}
	}
	if got := messages[1].Sources[0]; got.KnowledgeBase != "曝光专题" || got.Excerpt != "拍摄走动的人\n\n比较两种快门设置" {
		t.Fatalf("knowledge source lost its attribution or excerpt: %+v", got)
	}
}
