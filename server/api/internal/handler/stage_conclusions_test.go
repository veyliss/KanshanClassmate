package handler

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"kanshan.local/api/internal/provider"
	"kanshan.local/api/internal/repository"
)

func TestStageConclusionsThroughRouter(t *testing.T) {
	for _, status := range []string{"resolved", "pending"} {
		t.Run(status, func(t *testing.T) {
			const (
				question = "如何验证多个发送方全部退出？"
				followup = "有发送方提前退出时呢？"
				answer   = "先等待发送结束，再由协调者关闭通道。"
				evidence = answer + "[2]"
				note     = "我还想检查取消时的行为。"
				next     = "用 WaitGroup 做一个可取消的实验。"
				source   = "https://go.dev/ref/spec#Close"
			)
			branchQuestion := question
			if status == "pending" {
				branchQuestion = followup
			}
			suggestion := provider.ConclusionSuggestion{
				ConclusionDetails: provider.ConclusionDetails{Status: status, NextStep: next},
				Text:              answer,
				CitationNumbers:   []int{1},
			}
			invalidDraft, failTeaching := true, status == "pending"
			f := newPathFixture(t, func(request *http.Request) (*http.Response, error) {
				var input struct {
					Stream   bool
					Messages []provider.Turn
				}
				if err := json.NewDecoder(request.Body).Decode(&input); err != nil || len(input.Messages) < 2 {
					t.Fatalf("invalid model input: %v", err)
				}
				if !input.Stream {
					var branch provider.ConclusionContext
					if err := json.Unmarshal([]byte(input.Messages[1].Content), &branch); err != nil || branch.Stage != "Channel" ||
						branch.Branch != question || branch.Note != note || len(branch.Turns) != 2 || branch.Turns[0].Content != branchQuestion ||
						branch.Turns[1].Content != evidence || len(branch.Sources) != 2 || branch.Sources[0].Title != "Go 规范" ||
						branch.Turns[1].CitationMap[2] != 1 || branch.Turns[1].CitationMap[1] != 2 ||
						len(branch.Excerpts) != 1 || branch.Excerpts[0].Content != evidence || branch.Excerpts[0].CitationMap[2] != 1 ||
						branch.Excerpts[0].CitationMap[1] != 0 {
						t.Fatalf("wrong branch material: %+v (%v)", branch, err)
					}
					modelDraft := suggestion
					if invalidDraft {
						modelDraft.CitationNumbers = []int{3}
					}
					return pathModelResponse(modelDraft), nil
				}
				var lesson struct {
					Conclusion provider.ConclusionSuggestion `json:"stage_conclusion"`
					Sources    []struct{ Title, Site string }
				}
				if err := json.Unmarshal([]byte(input.Messages[1].Content), &lesson); err != nil ||
					lesson.Conclusion.ConclusionDetails != suggestion.ConclusionDetails || lesson.Conclusion.Text != suggestion.Text ||
					len(lesson.Sources) != 1 || lesson.Sources[0].Site != "go.dev" {
					t.Fatalf("wrong continuation context: %+v (%v)", lesson, err)
				}
				instructions := input.Messages[0].Content
				if !strings.Contains(instructions, "status 为 resolved 时接着应用结论") || !strings.Contains(instructions, "status 为 pending 时先设计验证方法") {
					t.Fatal("continuation lacked status-specific guidance")
				}
				if failTeaching {
					return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader("{}"))}, nil
				}
				delta, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{
					"delta": map[string]string{"content": "继续学习 [1]。"}, "finish_reason": "stop",
				}}})
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}},
					Body: io.NopCloser(strings.NewReader("data: " + string(delta) + "\n\ndata: [DONE]\n\n"))}, nil
			})
			node := func(id string) string { return "/goals/" + f.goal.ID + "/steps/" + id }
			notePath := func(id string) string { return node(id) + "/note" }
			path := func(id string) string { return notePath(id) + "/conclusions" }
			root, other := f.goal.Steps[0].ID, f.goal.Steps[1].ID
			call := func(method, path string, data any, key string, code int) *httptest.ResponseRecorder {
				t.Helper()
				raw := ""
				if data != nil {
					body, err := json.Marshal(data)
					if err != nil {
						t.Fatal(err)
					}
					raw = string(body)
				}
				return callLearning(t, f.router, method, path, f.owner, raw, key, code)
			}
			latest := func() *repository.NoteExcerpt {
				t.Helper()
				return payload[*repository.NoteExcerpt](t, call("GET", path(root)+"/latest", nil, "", 200))
			}
			branch := func(parent, key, title string) string {
				t.Helper()
				return payload[repository.BranchLocation](t, call("POST", node(parent)+"/branches", map[string]string{"question": title}, key, 201)).ID
			}
			parent := branch(root, "parent", "关闭通道")
			seed := func(step, key, ask string) (repository.ChatRound, string) {
				t.Helper()
				round, err := repository.StartReply(t.Context(), f.db, f.ownerID, f.goal.ConversationID, key, ask, step)
				if err != nil {
					t.Fatal(err)
				}
				sources := []provider.Source{
					{Title: "背景资料", Excerpt: "并发概览", URL: "https://go.dev/doc/", Provider: "zhihu"},
					{Title: "Go 规范", Excerpt: "内建函数 close", URL: source, Provider: "zhihu"},
				}
				if err := repository.SaveChatSources(t.Context(), f.db, round.Reply.ID, sources); err != nil {
					t.Fatal(err)
				}
				round.Reply.Content, round.Reply.Status, round.Reply.State = evidence, "completed", "idle"
				if err := repository.FinishReply(t.Context(), f.db, f.ownerID, round.Reply, nil); err != nil {
					t.Fatal(err)
				}
				return round, sources[1].ID
			}
			ancestor, foreignSource := seed(parent, "foreign", question)
			var child string
			if status == "pending" {
				child = payload[repository.BranchLocation](t, call("POST", node(parent)+"/branches",
					map[string]string{"source_id": ancestor.UserMessageID}, "child", 201)).ID
			} else {
				child = branch(parent, "child", question)
			}
			call("POST", path(child)+"/draft", nil, "", 409)
			call("PUT", notePath(child), repository.NoteEdit{Content: note}, "", 200)
			round, citedSource := seed(child, "branch-question", branchQuestion)
			call("POST", notePath(child)+"/excerpts", map[string]any{
				"kind": "message", "id": round.Reply.ID, "text": evidence, "citation_numbers": []int{2},
			}, "", 200)
			callLearning(t, f.router, "POST", path(child)+"/draft", f.other, "", "", 404)
			call("POST", path(child)+"/draft", nil, "", 503)
			invalidDraft = false
			draft := payload[struct {
				provider.ConclusionDetails
				Text    string
				Sources []provider.Source
			}](t, call("POST", path(child)+"/draft", nil, "", 200))
			if draft.ConclusionDetails != suggestion.ConclusionDetails || draft.Text != answer ||
				len(draft.Sources) != 1 || draft.Sources[0].ID != citedSource || latest() != nil {
				t.Fatalf("draft should have one scoped source and leave stage unchanged: %+v", draft)
			}
			input := map[string]any{"status": status, "text": answer, "next_step": next, "source_ids": []string{foreignSource}}
			call("POST", path(child), input, "", 400)
			input["source_ids"] = []string{citedSource}
			call("POST", path(root), input, "", 400)
			saved := payload[repository.NoteExcerpt](t, call("POST", path(child), input, "", 200))
			// A second conclusion can be latest while a repeated confirmation still returns the first entry.
			newer := payload[repository.NoteExcerpt](t, call("POST", path(child), map[string]string{
				"status": "pending", "text": "另一条待验证问题", "next_step": "另做一个实验",
			}, "", 200))
			repeat := payload[repository.NoteExcerpt](t, call("POST", path(child), input, "", 200))
			var originalNode string
			original := round.UserMessageID
			if status == "pending" {
				original, originalNode = ancestor.UserMessageID, parent
			}
			if saved.ID == "" || repeat.ID != saved.ID || saved.Origin.NodeID != child || saved.Origin.RootID != root ||
				saved.Origin.MessageID != original || saved.Origin.MessageNodeID != originalNode ||
				len(saved.Citations) != 1 || saved.Citations[0].Number != 1 || saved.Citations[0].Source.URL != source {
				t.Fatalf("wrong note entry: %+v", saved)
			}
			rootNote := payload[repository.LearningNote](t, call("GET", notePath(root), nil, "", 200))
			parentNote := payload[repository.LearningNote](t, call("GET", notePath(parent), nil, "", 200))
			if current := latest(); current == nil || current.ID != newer.ID || current.Origin != saved.Origin ||
				len(rootNote.Excerpts) != 2 || rootNote.Excerpts[0].Origin != saved.Origin || len(parentNote.Excerpts) != 0 {
				t.Fatal("confirmation must appear once in the owning stage, with the original question in both read endpoints")
			}

			messagePath := "/conversations/" + f.goal.ConversationID + "/messages"
			reply := map[string]string{"step_id": other, "content": "从这里继续", "conclusion_id": saved.ID}
			call("POST", messagePath, reply, "wrong-stage", 404)
			reply["step_id"] = root
			out := call("POST", messagePath, reply, "continue", 200)
			if failTeaching {
				if !strings.Contains(out.Body.String(), "event: error") {
					t.Fatal("expected a recoverable teaching failure")
				}
				call("DELETE", notePath(root)+"/excerpts/"+saved.ID, nil, "", 204)
				if current := latest(); current == nil || current.ID != newer.ID {
					t.Fatal("available conclusion changed after the earlier entry was deleted")
				}
				call("POST", messagePath, reply, "new-round", 404)
				failTeaching = false
				out = call("POST", messagePath, reply, "continue", 200)
			}
			if !strings.Contains(out.Body.String(), "event: done") || !strings.Contains(out.Body.String(), source) {
				t.Fatalf("teaching failed or lost citations: %s", out.Body)
			}
			history := payload[[]repository.ChatMessage](t, call("GET", messagePath, nil, "", 200))
			var linked bool
			for _, message := range history {
				linked = linked || (message.RequestID == "continue" && message.Role == "user" && message.ConclusionID == saved.ID)
			}
			if !linked {
				t.Fatal("continuation link missing from persisted conversation")
			}
		})
	}
}
