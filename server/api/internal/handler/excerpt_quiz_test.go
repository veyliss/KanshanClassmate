package handler

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"kanshan.local/api/internal/provider"
	"kanshan.local/api/internal/repository"
)

func TestExcerptQuizKeepsOriginalMaterialOnRetry(t *testing.T) {
	const material = "先休息一下。\n\n请帮我查官方文档。\n\n由协调者关闭通道。[2]"
	const prompt = "请出一道理解题，等我回答。"
	const sourceURL = "https://go.dev/ref/spec#Close"
	modelCalls := 0
	f := newPathFixture(t, func(req *http.Request) (*http.Response, error) {
		modelCalls++
		var input struct {
			Stream   bool
			Messages []provider.Turn
		}
		if err := json.NewDecoder(req.Body).Decode(&input); err != nil || !input.Stream || len(input.Messages) < 3 {
			t.Fatalf("unexpected quiz upstream request: %v", err)
		}
		var context struct {
			Quiz    provider.ConclusionPassage `json:"excerpt_quiz"`
			Sources []struct{ Title, Site string }
		}
		err := json.Unmarshal([]byte(input.Messages[1].Content), &context)
		if err != nil || context.Quiz.Content != material || len(context.Quiz.CitationMap) != 1 || context.Quiz.CitationMap[2] != 1 ||
			len(context.Sources) != 1 || context.Sources[0].Title != "Go 规范" || context.Sources[0].Site != "go.dev" ||
			input.Messages[len(input.Messages)-1].Content != prompt || !strings.Contains(input.Messages[0].Content, "等待用户回答后再给反馈") {
			t.Fatalf("unexpected quiz context: %+v (%v)", context, err)
		}
		if modelCalls == 1 {
			return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader("{}"))}, nil
		}
		const answer = `data: {"choices":[{"delta":{"content":"谁负责关闭通道？[1]"},"finish_reason":"stop"}]}` + "\n\ndata: [DONE]\n\n"
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}},
			Body: io.NopCloser(strings.NewReader(answer))}, nil
	})
	root, other := f.goal.Steps[0].ID, f.goal.Steps[1].ID
	round, err := repository.StartReply(t.Context(), f.db, f.ownerID, f.goal.ConversationID, "from", "谁关闭通道？", root)
	if err != nil {
		t.Fatal(err)
	}
	sources := []provider.Source{
		{Title: "背景资料", URL: "https://go.dev/doc/", Provider: "zhihu"},
		{Title: "Go 规范", URL: sourceURL, Provider: "zhihu"},
	}
	if err := repository.SaveChatSources(t.Context(), f.db, round.Reply.ID, sources); err != nil {
		t.Fatal(err)
	}
	round.Reply.Content, round.Reply.Status, round.Reply.State = material, "completed", "idle"
	if err := repository.FinishReply(t.Context(), f.db, f.ownerID, round.Reply, nil); err != nil {
		t.Fatal(err)
	}
	notePath := "/goals/" + f.goal.ID + "/steps/" + root + "/note/excerpts"
	extract, err := json.Marshal(map[string]any{"kind": "message", "id": round.Reply.ID, "text": material, "citation_numbers": []int{2}})
	if err != nil {
		t.Fatal(err)
	}
	item := payload[repository.NoteExcerpt](t, callLearning(t, f.router, "POST", notePath, f.owner, string(extract), "", 200))
	if len(item.Citations) != 1 || item.Citations[0].Source.URL != sourceURL {
		t.Fatalf("wrong source on excerpt: %+v", item)
	}
	chatPath := "/conversations/" + f.goal.ConversationID + "/messages"
	input := map[string]string{"step_id": other, "content": prompt, "excerpt_id": item.ID}
	sendAs := func(token *http.Cookie, key string, status int) string {
		t.Helper()
		body, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		return callLearning(t, f.router, "POST", chatPath, token, string(body), key, status).Body.String()
	}
	sendAs(f.owner, "wrong-stage", 404)
	input["step_id"] = root
	sendAs(f.other, "foreign", 404)
	input["reply_to_id"] = round.Reply.ID
	sendAs(f.owner, "combined", 400)
	delete(input, "reply_to_id")
	if out := sendAs(f.owner, "quiz", 200); !strings.Contains(out, "event: error") || strings.Contains(out, "sleepy") {
		t.Fatalf("expected a retriable quiz response: %s", out)
	}
	input["excerpt_id"] = "other-excerpt"
	sendAs(f.owner, "quiz", 409)
	input["excerpt_id"] = item.ID
	callLearning(t, f.router, "DELETE", notePath+"/"+item.ID, f.owner, "", "", 204)
	sendAs(f.owner, "new-quiz", 404)
	for range 2 {
		if out := sendAs(f.owner, "quiz", 200); !strings.Contains(out, "event: done") || !strings.Contains(out, sourceURL) {
			t.Fatalf("quiz retry lost the answer or its source: %s", out)
		}
	}
	history := payload[[]repository.ChatMessage](t, callLearning(t, f.router, "GET", chatPath, f.owner, "", "", 200))
	if modelCalls != 2 || len(history) != 4 || history[2].ExcerptID != item.ID || history[2].Content != prompt ||
		history[3].Status != "completed" || history[3].State == "sleepy" || len(history[3].Sources) != 1 || history[3].Sources[0].URL != sourceURL {
		t.Fatalf("quiz not saved as a single turn with original material: %+v", history)
	}
}
