package handler

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"kanshan.local/api/internal/provider"
	"kanshan.local/api/internal/repository"
)

func TestLearningResultKeepsEvidenceInItsOwnConclusionOrQuiz(t *testing.T) {
	const (
		material   = "由协调者等待发送结束后再关闭通道。[1]"
		sourceURL  = "https://go.dev/ref/spec#Close"
		experiment = "缓冲区满时执行取消，两个发送方都在超时前退出。"
		answer     = "任何一个发送方退出后都可以关闭通道。"
	)
	var failFeedback bool
	f := newPathFixture(t, func(req *http.Request) (*http.Response, error) {
		var model struct {
			Messages []provider.Turn
		}
		if err := json.NewDecoder(req.Body).Decode(&model); err != nil || len(model.Messages) < 3 {
			t.Fatalf("invalid teaching request: %v", err)
		}
		var context struct {
			Evidence *struct{ Kind, Material string } `json:"learning_evidence"`
			Lesson   struct {
				SelectedReply string `json:"selected_reply"`
			}
			Sources []struct{ Site string }
		}
		if err := json.Unmarshal([]byte(model.Messages[1].Content), &context); err != nil {
			t.Fatal(err)
		}
		text := "谁应该负责关闭通道？[1]"
		if context.Evidence != nil {
			if context.Lesson.SelectedReply != text || context.Evidence.Material != material ||
				len(context.Sources) != 1 || context.Sources[0].Site != "go.dev" ||
				!strings.Contains(model.Messages[0].Content, "最终状态由用户确认") {
				t.Fatalf("feedback did not receive the exact question and source: %+v", context)
			}
			last := model.Messages[len(model.Messages)-1].Content
			switch context.Evidence.Kind {
			case "conclusion":
				if last != experiment {
					t.Fatalf("wrong experiment: %q", last)
				}
				text = "这个实验支持缓冲区写满时仍可退出。[1]"
			case "quiz":
				if last != answer {
					t.Fatalf("wrong answer: %q", last)
				}
				text = "需要区分发送方和负责关闭的协调者。[1]"
			default:
				t.Fatalf("unexpected feedback kind: %q", context.Evidence.Kind)
			}
			if failFeedback {
				return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader("{}"))}, nil
			}
		}
		frame := fmt.Sprintf("data: {\"choices\":[{\"delta\":{\"content\":%q},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n", text)
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(frame))}, nil
	})
	call := func(method, path string, cookie *http.Cookie, input any, key string, code int) *httptest.ResponseRecorder {
		t.Helper()
		raw := ""
		if input != nil {
			body, err := json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
			raw = string(body)
		}
		return callLearning(t, f.router, method, path, cookie, raw, key, code)
	}
	root, other := f.goal.Steps[0].ID, f.goal.Steps[1].ID
	nodePath := "/goals/" + f.goal.ID + "/steps/"
	chatPath := "/conversations/" + f.goal.ConversationID + "/messages"
	branch := payload[repository.BranchLocation](t, call("POST", nodePath+root+"/branches", f.owner, map[string]string{"question": "关闭通道"}, "branch", 201))
	seed, err := repository.StartReply(t.Context(), f.db, f.ownerID, f.goal.ConversationID, "seed", "怎么收尾？", branch.ID)
	if err != nil {
		t.Fatal(err)
	}
	sources := []provider.Source{{Title: "Go 规范", URL: sourceURL, Provider: "zhihu"}}
	if err := repository.SaveChatSources(t.Context(), f.db, seed.Reply.ID, sources); err != nil {
		t.Fatal(err)
	}
	seed.Reply.Content, seed.Reply.Status, seed.Reply.State = material, "completed", "idle"
	if err := repository.FinishReply(t.Context(), f.db, f.ownerID, seed.Reply, nil); err != nil {
		t.Fatal(err)
	}
	conclusion := func(text string) repository.NoteExcerpt {
		return payload[repository.NoteExcerpt](t, call("POST", nodePath+branch.ID+"/note/conclusions", f.owner,
			map[string]any{"status": "pending", "text": text, "next_step": "运行取消实验", "source_ids": []string{sources[0].ID}}, "", 200))
	}
	first, newer := conclusion(material), conclusion("另一条待验证结论")
	excerpt := payload[repository.NoteExcerpt](t, call("POST", nodePath+root+"/note/excerpts", f.owner,
		map[string]any{"kind": "message", "id": seed.Reply.ID, "text": material}, "", 200))
	getReply := func(requestID string) repository.ChatMessage {
		t.Helper()
		items := payload[[]repository.ChatMessage](t, call("GET", chatPath, f.owner, nil, "", 200))
		for _, item := range items {
			if item.RequestID == requestID && item.Role == "assistant" {
				return item
			}
		}
		t.Fatalf("missing reply %q", requestID)
		return repository.ChatMessage{}
	}
	conclusionInput := map[string]string{"step_id": root, "content": "从结论继续", "conclusion_id": first.ID}
	call("POST", chatPath, f.owner, conclusionInput, "conclusion", 200)
	question := getReply("conclusion")
	evidence := map[string]string{"step_id": other, "content": experiment, "evidence_for_id": question.ID}
	call("POST", chatPath, f.owner, evidence, "different-stage", 404)
	evidence["step_id"] = root
	evidence["evidence_for_id"] = seed.Reply.ID
	call("POST", chatPath, f.owner, evidence, "wrong-target", 404)
	evidence["evidence_for_id"] = question.ID
	failFeedback = true
	call("POST", chatPath, f.owner, evidence, "evidence", 200)
	feedback := getReply("evidence")
	resultPath := func(id string) string { return chatPath + "/" + id + "/learning-result" }
	path := resultPath(feedback.ID)
	put := func(path, status string, version, code int) *httptest.ResponseRecorder {
		return call("PUT", path, f.owner, map[string]any{"status": status, "revision": version}, "", code)
	}
	put(path, "needs_practice", 0, 404)
	failFeedback = false
	call("POST", chatPath, f.owner, evidence, "evidence", 200)
	call("GET", path, f.other, nil, "", 404)
	draft := payload[repository.LearningResultDraft](t, call("GET", path, f.owner, nil, "", 200))
	if draft.Material.ID != first.ID || draft.Evidence != experiment || draft.Current != nil || len(draft.Material.Citations) != 1 ||
		draft.Material.Citations[0].Source.URL != sourceURL {
		t.Fatalf("wrong unconfirmed draft: %+v", draft)
	}
	practice := payload[repository.LearningResult](t, put(path, "needs_practice", 0, 200))
	replay := payload[repository.LearningResult](t, put(path, "needs_practice", 0, 200))
	if practice.ReviewID == nil || replay.ReviewID == nil || *practice.ReviewID != *replay.ReviewID || replay.Revision != 1 {
		t.Fatalf("duplicate confirmation changed the practice task: %+v %+v", practice, replay)
	}
	put(path, "resolved", 0, 409)

	call("POST", chatPath, f.owner, map[string]string{"step_id": root, "content": "请出题", "excerpt_id": excerpt.ID}, "quiz", 200)
	quiz := getReply("quiz")
	call("POST", chatPath, f.owner, map[string]string{"step_id": root, "content": answer, "evidence_for_id": quiz.ID}, "answer", 200)
	quizFeedback := getReply("answer")
	attempt := payload[repository.LearningResult](t, put(resultPath(quizFeedback.ID), "needs_practice", 0, 200))
	if attempt.ReviewID == nil || *attempt.ReviewID == *practice.ReviewID || attempt.QuestionID != quiz.ID {
		t.Fatalf("quiz replaced the conclusion practice: %+v", attempt)
	}
	saved := payload[repository.LearningResult](t, put(path, "resolved", 1, 200))
	if saved.FeedbackID != feedback.ID || saved.Revision != 2 {
		t.Fatalf("wrong resolved result: %+v", saved)
	}
	note := payload[repository.LearningNote](t, call("GET", nodePath+root+"/note", f.owner, nil, "", 200))
	if len(note.Excerpts) != 3 || note.Excerpts[0].ID != first.ID || note.Excerpts[0].Conclusion.Status != "resolved" ||
		note.Excerpts[0].Result == nil || note.Excerpts[0].Result.Evidence != experiment || note.Excerpts[0].Origin.MessageID != seed.UserMessageID ||
		note.Excerpts[0].Citations[0].Source.URL != sourceURL ||
		note.Excerpts[1].ID != newer.ID || note.Excerpts[1].Result != nil || note.Excerpts[1].Conclusion.Status != "pending" ||
		note.Excerpts[2].ID != excerpt.ID || note.Excerpts[2].Result == nil || note.Excerpts[2].Result.FeedbackID != quizFeedback.ID {
		t.Fatalf("results went to the wrong note or lost provenance: %+v", note)
	}
	tasks := payload[[]repository.ReviewTask](t, call("GET", "/review-tasks", f.owner, nil, "", 200))
	if len(tasks) != 2 || tasks[0].ID != *attempt.ReviewID || tasks[0].Status != "needs_practice" ||
		tasks[0].ResultMessageID != quizFeedback.ID || !strings.Contains(tasks[0].Focus, "协调者") ||
		tasks[1].ID != *practice.ReviewID || tasks[1].Status != "mastered" {
		t.Fatalf("wrong practice list: %+v", tasks)
	}
	reviewPath := "/review-tasks/" + *practice.ReviewID
	reopen := func(revision int) repository.ReviewTask {
		t.Helper()
		return payload[repository.ReviewTask](t, call("PUT", reviewPath+"/result", f.owner,
			map[string]any{"status": "needs_practice", "revision": revision}, "", 200))
	}
	readReview := func() repository.ReviewTask {
		t.Helper()
		return payload[repository.ReviewTask](t, call("GET", reviewPath, f.owner, nil, "", 200))
	}
	reopened := reopen(tasks[1].Revision)
	put(path, "resolved", saved.Revision-1, 200)
	if task := readReview(); task.Status != "needs_practice" || task.Revision != reopened.Revision {
		t.Fatalf("replaying the earlier confirmation changed the reopened task: %+v", task)
	}
	reconfirmed := payload[repository.LearningResult](t, put(path, "resolved", saved.Revision, 200))
	mastered := readReview()
	if mastered.Status != "mastered" || mastered.Revision != reopened.Revision+1 ||
		reconfirmed.ReviewID == nil || *reconfirmed.ReviewID != mastered.ID || reconfirmed.Revision != saved.Revision+1 {
		t.Fatalf("fresh confirmation should mark the same review task mastered: result %+v, task %+v", reconfirmed, mastered)
	}
	put(path, "resolved", saved.Revision, 200)
	if replayed := readReview(); replayed.Revision != mastered.Revision {
		t.Fatalf("retry changed the review task version: %+v", replayed)
	}
	refreshed := payload[repository.LearningResultDraft](t, call("GET", path, f.owner, nil, "", 200))
	tasks = payload[[]repository.ReviewTask](t, call("GET", "/review-tasks", f.owner, nil, "", 200))
	if refreshed.Current == nil || refreshed.Current.Revision != reconfirmed.Revision || len(tasks) != 2 {
		t.Fatalf("refresh should return one current result and keep the existing review list: %+v, %+v", refreshed, tasks)
	}
	reopenedAgain := reopen(mastered.Revision)
	put(path, "resolved", saved.Revision, 200)
	if task := readReview(); task.Status != "needs_practice" || task.Revision != reopenedAgain.Revision {
		t.Fatalf("replaying the latest confirmation should not undo a later self-assessment: %+v", task)
	}
	call("POST", chatPath, f.owner, map[string]string{"step_id": root, "content": "再出一道题", "excerpt_id": excerpt.ID}, "quiz-2", 200)
	secondQuiz := getReply("quiz-2")
	call("POST", chatPath, f.owner, map[string]string{"step_id": root, "content": answer, "evidence_for_id": secondQuiz.ID}, "answer-2", 200)
	secondQuizFeedback := getReply("answer-2")
	secondAttempt := payload[repository.LearningResult](t, put(resultPath(secondQuizFeedback.ID), "resolved", 0, 200))
	note = payload[repository.LearningNote](t, call("GET", nodePath+root+"/note", f.owner, nil, "", 200))
	if secondAttempt.ReviewID != nil || note.Excerpts[2].Result == nil || note.Excerpts[2].Result.FeedbackID != secondQuizFeedback.ID {
		t.Fatalf("the second quiz should have a separate result and appear as the latest attempt: %+v", secondAttempt)
	}
	call("DELETE", nodePath+root+"/note/excerpts/"+first.ID, f.owner, nil, "", 204)
	call("GET", "/review-tasks/"+*practice.ReviewID, f.owner, nil, "", 404)
	if result := getReply("quiz").LearningResult; result == nil || result.FeedbackID != quizFeedback.ID {
		t.Fatalf("the quiz result should remain in its conversation: %+v", result)
	}
}
