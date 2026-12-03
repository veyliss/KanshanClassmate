package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kanshan.local/api/internal/provider"
	"kanshan.local/api/internal/repository"
	"kanshan.local/api/internal/zhihu"
)

const zhidaEndpoint = "/explore/zhida"

func zhidaFixture(t *testing.T, client *provider.Client) (http.Handler, *http.Cookie) {
	t.Helper()
	db, err := repository.OpenSQLite(t.Context(), filepath.Join(t.TempDir(), "zhida.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	router := NewRouter(db, client)
	session := callLearning(t, router, "POST", "/session", nil, "", "", 200)
	return router, session.Result().Cookies()[0]
}

func TestZhidaStreamsAnswerWithAttribution(t *testing.T) {
	t.Setenv("ZHIHU_BASE_URL", "https://zhihu.example.org")
	t.Setenv("ZHIHU_ACCESS_SECRET", "fixture-credential")
	t.Setenv("ZHIHU_ZHIDA_MODEL", zhihu.ModelThinking)
	t.Setenv("ZHIHU_TIMEOUT", "5s")
	t.Setenv("DEEPSEEK_API_KEY", "fixture-deepseek")
	client := provider.FromEnv()
	client.HTTPClient = &http.Client{Transport: upstreamFixture(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.String() != "https://zhihu.example.org/v1/chat/completions" ||
			r.Header.Get("Authorization") != "Bearer fixture-credential" || r.Header.Get("X-Request-Timestamp") == "" ||
			r.Header.Get("Accept") != "text/event-stream" {
			t.Fatalf("unexpected Zhihu request: %s %s", r.Method, r.URL)
		}
		if deadline, ok := r.Context().Deadline(); !ok || time.Until(deadline) > 5*time.Second {
			t.Fatal("Zhida did not use the configured timeout")
		}
		var body zhihu.ChatRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Model != zhihu.ModelThinking || !body.Stream ||
			len(body.Messages) != 1 || body.Messages[0] != (zhihu.Message{Role: "user", Content: "如何理解通道？"}) {
			t.Fatalf("unexpected Zhida body: %+v (%v)", body, err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, ": heartbeat\n\n")
		fmt.Fprint(w, `data: {"id":"answer","choices":[{"index":0,"delta":{"reasoning_content":"thought"},"finish_reason":null}]}`+"\n\n")
		fmt.Fprint(w, `data: {"id":"answer","choices":[{"index":0,"delta":{"content":"可以把通道理解成管道。"},"finish_reason":null}]}`+"\n\n")
		fmt.Fprint(w, `data: {"id":"answer","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`+"\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	})}
	router, session := zhidaFixture(t, client)
	result := callLearning(t, router, "POST", zhidaEndpoint, session, `{"question":"  如何理解通道？  "}`, "", 200)
	if result.Header().Get("Content-Type") != "text/event-stream; charset=utf-8" || result.Header().Get("Cache-Control") != "no-store" ||
		result.Header().Get("X-Accel-Buffering") != "no" || !result.Flushed {
		t.Fatalf("missing streaming headers: %v", result.Header())
	}
	want := "event: delta\ndata: {\"text\":\"可以把通道理解成管道。\"}\n\nevent: done\ndata: {\"provider\":\"zhihu_zhida\"}\n\n"
	if result.Body.String() != want {
		t.Fatalf("wrong Zhida answer stream: %s", result.Body.String())
	}
	home := payload[repository.Home](t, callLearning(t, router, "GET", "/home", session, "", "", 200))
	if len(home.Goals) != 0 || home.TotalXP != 0 {
		t.Fatalf("Zhida changed learning progress: %+v", home)
	}
}

func TestZhidaSeparatesInputAndSetupErrors(t *testing.T) {
	router, session := zhidaFixture(t, &provider.Client{})
	callLearning(t, router, "POST", zhidaEndpoint, nil, `{"question":"示例"}`, "", 401)
	for _, body := range []string{
		`{"question":"  "}`, `{"question":2}`, `{"messages":[]}`, `{"question":"示例","model":"other"}`, `{"question":"示例"}{}`,
		`{"question":"` + strings.Repeat("问", 2001) + `"}`,
		`{"question":"示例"}` + strings.Repeat(" ", 32<<10),
	} {
		result := callLearning(t, router, "POST", zhidaEndpoint, session, body, "", 400)
		if payload[map[string]string](t, result)["code"] != "invalid_request" {
			t.Fatalf("wrong invalid question response: %s", result.Body.String())
		}
	}
	valid := `{"question":"` + strings.Repeat("问", 2000) + `"}`
	result := callLearning(t, router, "POST", zhidaEndpoint, session, valid, "", 200)
	if !strings.HasPrefix(result.Body.String(), "event: error\n") || !strings.Contains(result.Body.String(), `"code":"zhida_not_configured"`) ||
		strings.Contains(result.Body.String(), "event: done") {
		t.Fatalf("missing configuration reported as success: %s", result.Body.String())
	}
}

func TestZhidaReportsTruncatedOrOversizedAnswer(t *testing.T) {
	for _, tc := range []struct {
		name  string
		text  string
		delta bool
	}{
		{name: "missing terminal frame", text: "回答片段", delta: true},
		{name: "answer too large", text: strings.Repeat("x", (256<<10)+1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &provider.Client{
				ZhihuBaseURL: "https://zhihu.example.org", ZhihuSecret: "fixture-credential",
				HTTPClient: &http.Client{Transport: upstreamFixture(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprintf(w, `data: {"id":"answer","choices":[{"index":0,"delta":{"content":%q},"finish_reason":"stop"}]}`+"\n\n", tc.text)
				})},
			}
			router, session := zhidaFixture(t, client)
			body := callLearning(t, router, "POST", zhidaEndpoint, session, `{"question":"了解通道"}`, "", 200).Body.String()
			if strings.Contains(body, "event: delta") != tc.delta || !strings.Contains(body, `"code":"zhida_incomplete_response"`) || strings.Contains(body, "event: done") {
				t.Fatalf("incomplete answer reported incorrectly: %q", body)
			}
		})
	}
}

func TestZhidaCancellationClosesUpstreamRequest(t *testing.T) {
	upstreamReady, upstreamCanceled := make(chan struct{}), make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, ": heartbeat\n\n")
		w.(http.Flusher).Flush()
		close(upstreamReady)
		select {
		case <-r.Context().Done():
			close(upstreamCanceled)
		case <-time.After(4 * time.Second):
		}
	}))
	defer upstream.Close()
	router, session := zhidaFixture(t, &provider.Client{ZhihuBaseURL: upstream.URL, ZhihuSecret: "fixture-credential"})
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	request := httptest.NewRequestWithContext(ctx, "POST", "/api/v1"+zhidaEndpoint, strings.NewReader(`{"question":"等待直答"}`))
	request.AddCookie(session)
	out := httptest.NewRecorder()
	returned := make(chan struct{})
	go func() {
		defer close(returned)
		router.ServeHTTP(out, request)
	}()
	select {
	case <-upstreamReady:
	case <-ctx.Done():
		t.Fatal("no upstream request")
	}
	cancel()
	for _, done := range []<-chan struct{}{upstreamCanceled, returned} {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("Zhida stream did not release its request after cancellation")
		}
	}
	if out.Body.Len() != 0 {
		t.Fatalf("canceled answer emitted a terminal event: %s", out.Body.String())
	}
}
