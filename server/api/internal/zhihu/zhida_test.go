package zhihu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestZhidaUsesDocumentedModelsAndOnlyThreeRequestFields(t *testing.T) {
	for _, model := range []string{"", ModelFast, ModelThinking, ModelAgent} {
		t.Run(model, func(t *testing.T) {
			expected := model
			if expected == "" {
				expected = ModelFast
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]json.RawMessage
				if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" || json.NewDecoder(r.Body).Decode(&body) != nil {
					t.Error("unexpected Zhida request")
				}
				if len(body) != 3 || string(body["model"]) != strconv.Quote(expected) || string(body["stream"]) != "false" || len(body["messages"]) == 0 {
					t.Errorf("unexpected Zhida fields: %v", body)
				}
				timestamp, err := strconv.ParseInt(r.Header.Get("X-Request-Timestamp"), 10, 64)
				if err != nil || timestamp < time.Now().Unix()-5 || timestamp > time.Now().Unix()+5 || r.Header.Get("Authorization") != "Bearer local-test" {
					t.Error("missing or invalid authentication")
				}
				fmt.Fprint(w, `{"id":"chat-fixture","choices":[{"index":0,"message":{"role":"assistant","reasoning_content":"推理过程","content":"最终回答"},"finish_reason":"stop"}]}`)
			}))
			defer server.Close()
			client, err := New(Config{BaseURL: server.URL, AccessSecret: "local-test"})
			if err != nil {
				t.Fatal(err)
			}
			response, err := client.Chat(t.Context(), ChatRequest{Model: model, Messages: []Message{{Role: "user", Content: "解释Channel"}}, Stream: true})
			if err != nil || len(response.Choices) != 1 || response.Choices[0].Message.Content != "最终回答" || response.Choices[0].Message.ReasoningContent != "推理过程" {
				t.Fatalf("chat response lost content: %+v %v", response, err)
			}
		})
	}
}

func TestZhidaStreamPreservesReasoningAndAnswer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body ChatRequest
		if json.NewDecoder(r.Body).Decode(&body) != nil || !body.Stream || body.Model != ModelThinking {
			t.Error("stream options not sent")
		}
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		fmt.Fprint(w, ": keep-alive\r\n\r\n")
		fmt.Fprint(w, "data: {\"id\":\"stream-fixture\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"reasoning_content\":\"先想一想\"},\"finish_reason\":null}]}\r\n\r\n")
		fmt.Fprint(w, "data: {\"id\":\"stream-fixture\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"中文回答😀\"},\"finish_reason\":null}]}\n\n")
		fmt.Fprint(w, "data: {\"id\":\"stream-fixture\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	client, err := New(Config{BaseURL: server.URL, AccessSecret: "local-test", Model: ModelThinking})
	if err != nil {
		t.Fatal(err)
	}
	var reasoning, answer strings.Builder
	var stopped bool
	err = client.ChatStream(t.Context(), ChatRequest{Messages: []Message{{Role: "user", Content: "问题"}}}, func(chunk ChatChunk) error {
		for _, choice := range chunk.Choices {
			reasoning.WriteString(choice.Delta.ReasoningContent)
			answer.WriteString(choice.Delta.Content)
			if choice.FinishReason != nil {
				stopped = *choice.FinishReason == "stop"
			}
		}
		return nil
	})
	if err != nil || reasoning.String() != "先想一想" || answer.String() != "中文回答😀" || !stopped {
		t.Fatalf("incomplete stream: %q %q %t %v", reasoning.String(), answer.String(), stopped, err)
	}
}

func TestZhidaStreamRejectsIncompleteOrInconsistentResponses(t *testing.T) {
	content := "data: {\"id\":\"fixture\",\"choices\":[{\"delta\":{\"content\":\"回答\"}}]}\n\n"
	stop := "data: {\"id\":\"fixture\",\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n"
	for _, body := range []string{
		content,
		content + "data: [DONE]\n\n",
		stop + "data: [DONE]\n\n",
		"data: {\"id\":\"fixture\",\"choices\":[{\"delta\":{\"reasoning_content\":\"只有推理\"}}]}\n\n" + stop + "data: [DONE]\n\n",
		content + "data: {\"id\":\"changed\",\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n",
		content + "data: {\"id\":\"fixture\",\"choices\":[{\"delta\":{},\"finish_reason\":\"error\"}],\"error\":{\"code\":\"internal_error\"}}\n\ndata: [DONE]\n\n",
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, body)
		}))
		client, err := New(Config{BaseURL: server.URL, AccessSecret: "local-test"})
		if err != nil {
			t.Fatal(err)
		}
		err = client.ChatStream(t.Context(), ChatRequest{Messages: []Message{{Role: "user", Content: "问题"}}}, func(ChatChunk) error { return nil })
		server.Close()
		if err == nil {
			t.Fatalf("accepted invalid stream: %q", body)
		}
	}
}

func TestZhidaRejectsEmptySynchronousAnswers(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"id":"fixture","choices":[{"message":{"reasoning_content":"只有推理"},"finish_reason":"stop"}]}`)
	}))
	defer server.Close()
	client, err := New(Config{BaseURL: server.URL, AccessSecret: "local-test"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Chat(t.Context(), ChatRequest{Messages: []Message{{Role: "user", Content: "问题"}}}); err == nil {
		t.Fatal("empty answer accepted")
	}
}

func TestZhidaStreamPreservesConsumerErrorAndCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"id\":\"fixture\",\"choices\":[{\"delta\":{\"content\":\"回答\"}}]}\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer server.Close()
	client, err := New(Config{BaseURL: server.URL, AccessSecret: "local-test"})
	if err != nil {
		t.Fatal(err)
	}
	request := ChatRequest{Messages: []Message{{Role: "user", Content: "问题"}}}
	stopped := errors.New("consumer stopped")
	if err := client.ChatStream(t.Context(), request, func(ChatChunk) error { return stopped }); !errors.Is(err, stopped) {
		t.Fatalf("consumer error replaced: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err = client.ChatStream(ctx, request, func(ChatChunk) error { cancel(); return nil })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}
}

func TestZhidaRejectsInvalidInputAndAuthenticatedRedirect(t *testing.T) {
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path == "/moved" {
			t.Error("followed authenticated redirect")
		}
		http.Redirect(w, r, "/moved", http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	client, err := New(Config{BaseURL: server.URL, AccessSecret: "local-test", HTTPClient: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	for _, request := range []ChatRequest{
		{Model: "unknown", Messages: []Message{{Role: "user", Content: "问题"}}},
		{Messages: []Message{}},
		{Messages: []Message{{Role: "user", Content: " "}}},
	} {
		if _, err := client.Chat(t.Context(), request); err == nil {
			t.Fatal("invalid chat input accepted")
		}
	}
	if calls != 0 {
		t.Fatal("invalid input reached upstream")
	}
	if _, err := client.Chat(t.Context(), ChatRequest{Messages: []Message{{Role: "user", Content: "问题"}}}); err == nil || calls != 1 {
		t.Fatalf("unexpected redirect handling: %v, calls %d", err, calls)
	}
}
