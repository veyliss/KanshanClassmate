package handler

import (
	"encoding/json"
	"net/http"
	"reflect"
	"sync"
	"testing"

	"kanshan.local/api/internal/provider"
	"kanshan.local/api/internal/repository"
)

func TestLearningBranchesAndMilestoneExtension(t *testing.T) {
	milestones := []provider.Step{
		{Title: "并发控制", Description: "能取消后台任务"},
		{Title: "服务交付", Description: "部署并发服务"},
	}
	const goalTitle = "从 Go 基础到部署并发服务"
	f := newPathFixture(t, func(request *http.Request) (*http.Response, error) {
		var body struct{ Messages []provider.Turn }
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.Messages[1].Content == goalTitle {
			return pathModelResponse(provider.GoalPlan{
				Steps: []provider.Step{{Title: "Channel", Description: "用通道传递数据"}}, Milestones: milestones,
			}), nil
		}
		var input provider.PathAdjustmentInput
		if err := json.Unmarshal([]byte(body.Messages[1].Content), &input); err != nil {
			t.Fatal(err)
		}
		if input.Feedback == "改成进程退出练习" && input.Milestone == nil {
			return adjustmentModelResponse("调整当前段落", 1), nil
		}
		if input.Milestone == nil || *input.Milestone != milestones[0] || len(input.Steps) != 1 || !input.Steps[0].Completed {
			t.Fatalf("extend input: %+v", input)
		}
		return adjustmentModelResponse("细化并发控制", 2), nil
	})
	goal := payload[repository.Goal](t, callLearning(t, f.router, "POST", "/goals", f.owner, `{"title":"`+goalTitle+`"}`, "long", 201))
	if len(goal.Steps) != 1 || len(goal.Milestones) != 2 {
		t.Fatalf("initial plan: %+v", goal)
	}
	root := goal.Steps[0].ID
	path := "/goals/" + goal.ID
	branches := func(id string) string { return path + "/steps/" + id + "/branches" }
	previewBody := `{"mode":"extend","expected_version":1}`
	callLearning(t, f.router, "POST", path+"/path-adjustments", f.owner, previewBody, "", 409)

	const mainQuestion = "在 Go 中怎么传数据？"
	main, err := repository.StartReply(t.Context(), f.db, f.ownerID, goal.ConversationID, "main", mainQuestion, root)
	if err != nil {
		t.Fatal(err)
	}
	main.Reply.Status, main.Reply.Content = "completed", "可以用通道发送和接收。"
	main.Reply.State = "idle"
	if err := repository.FinishReply(t.Context(), f.db, f.ownerID, main.Reply, nil); err != nil {
		t.Fatal(err)
	}
	sourceBody := `{"source_id":"` + main.UserMessageID + `"}`
	branch := payload[repository.BranchLocation](t, callLearning(t, f.router, "POST", branches(root), f.owner, sourceBody, "from-message", 201))
	repeat := payload[repository.BranchLocation](t, callLearning(t, f.router, "POST", branches(root), f.owner, sourceBody, "different-key", 201))
	if branch.ID != repeat.ID || branch.Title != mainQuestion || branch.SourceID != main.UserMessageID {
		t.Fatalf("source branch: %+v, repeat %+v", branch, repeat)
	}
	callLearning(t, f.router, "POST", branches(root), f.owner, `{"question":"换一个"}`, "from-message", 409)
	callLearning(t, f.router, "POST", branches(branch.ID), f.owner, sourceBody, "wrong-parent", 404)
	child := payload[repository.BranchLocation](t, callLearning(t, f.router, "POST", branches(branch.ID), f.owner, `{"question":"内存模型如何定义同步？"}`, "child", 201))
	sibling := payload[repository.BranchLocation](t, callLearning(t, f.router, "POST", branches(root), f.owner, `{"question":"多个发送方如何关闭通道？"}`, "sibling", 201))
	if len(child.Ancestors) != 2 || child.Ancestors[0].ID != root || child.Ancestors[1].ID != branch.ID ||
		child.Ancestors[1].SourceID != main.UserMessageID {
		t.Fatalf("nested branch: %+v", child)
	}
	callLearning(t, f.router, "GET", path+"/branches/"+child.ID, f.other, "", "", 404)
	callLearning(t, f.router, "POST", branches(root), f.other, `{"question":"其他会话"}`, "owner-only", 404)
	callLearning(t, f.router, "GET", "/goals/"+f.goal.ID+"/branches/"+child.ID, f.owner, "", "", 404)
	callLearning(t, f.router, "POST", branches(f.goal.Steps[0].ID), f.owner, `{"question":"跨目标"}`, "wrong-goal", 404)
	list := payload[struct{ Branches []repository.Branch }](t, callLearning(t, f.router, "GET", branches(root), f.owner, "", "", 200))
	if len(list.Branches) != 2 || list.Branches[0].ID != branch.ID || list.Branches[0].BranchCount != 1 || list.Branches[1].ID != sibling.ID {
		t.Fatalf("branch list: %+v", list)
	}
	if f.home(t).TotalXP != 0 {
		t.Fatal("opening branches changed XP")
	}
	callLearning(t, f.router, "PUT", path+"/steps/"+child.ID+"/completion", f.owner, "", "", 409)

	round, err := repository.StartReply(t.Context(), f.db, f.ownerID, goal.ConversationID, "branch-first", "我想进一步了解同步", branch.ID)
	if err != nil {
		t.Fatal(err)
	}
	lesson, history, err := repository.LessonContext(t.Context(), f.db, f.ownerID, goal.ConversationID, "branch-first")
	if err != nil || len(history) != 0 || lesson.Stage != mainQuestion || lesson.ParentTopic != "Channel" || lesson.BranchContext != main.Reply.Content || !round.Reply.IsBranch {
		t.Fatalf("branch context: %+v, %+v, %v", lesson, history, err)
	}
	sources := []provider.Source{{Title: "Go Channel", Excerpt: "通道同步", URL: "https://www.zhihu.com/question/123"}}
	if err := repository.SaveChatSources(t.Context(), f.db, round.Reply.ID, sources); err != nil {
		t.Fatal(err)
	}
	round.Reply.Status, round.Reply.Content = "completed", "我们来看看同步机制。[1]"
	round.Reply.State = "idle"
	if err := repository.FinishReply(t.Context(), f.db, f.ownerID, round.Reply, nil); err != nil {
		t.Fatal(err)
	}
	card := payload[repository.KnowledgeCard](t, callLearning(t, f.router, "POST", "/knowledge-cards", f.owner,
		`{"message_id":"`+round.Reply.ID+`"}`, "", 201))
	if len(card.Sources) != 1 || card.StepID != branch.ID || card.Sources[0].URL != sources[0].URL {
		t.Fatalf("branch card: %+v", card)
	}
	replyPath := "/conversations/" + goal.ConversationID + "/messages"
	callLearning(t, f.router, "POST", replyPath, f.owner, `{"content":"这是什么意思？","step_id":"`+root+`","reply_to_id":"`+round.Reply.ID+`"}`, "cross-branch-reference", 404)
	for _, check := range []struct{ key, node, previous string }{
		{"branch-next", branch.ID, "我想进一步了解同步"},
		{"main-next", root, mainQuestion},
	} {
		next, err := repository.StartReply(t.Context(), f.db, f.ownerID, goal.ConversationID, check.key, "继续", check.node)
		if err != nil {
			t.Fatal(err)
		}
		_, history, err := repository.LessonContext(t.Context(), f.db, f.ownerID, goal.ConversationID, check.key)
		if err != nil || len(history) != 2 || history[0].Content != check.previous {
			t.Fatalf("history for %s: %+v, %v", check.key, history, err)
		}
		next.Reply.Status = "failed"
		next.Reply.State = "idle"
		if err := repository.FinishReply(t.Context(), f.db, f.ownerID, next.Reply, nil); err != nil {
			t.Fatal(err)
		}
	}

	callLearning(t, f.router, "PUT", path+"/steps/"+root+"/completion", f.owner, "", "", 200)
	makePreview := func() repository.PathAdjustment {
		return payload[repository.PathAdjustment](t, callLearning(t, f.router, "POST", path+"/path-adjustments", f.owner, previewBody, "", 201))
	}
	preview, competing := makePreview(), makePreview()
	if preview.Mode != "extend" || len(preview.KeptSteps) != 1 || preview.KeptSteps[0].ID != root || len(preview.ReplacementSteps) != 2 {
		t.Fatalf("preview: %+v", preview)
	}
	confirm := path + "/path-adjustments/" + preview.ID + "/confirm"
	var confirmations sync.WaitGroup
	for range 2 {
		confirmations.Go(func() {
			result := payload[map[string]int](t, callLearning(t, f.router, "PUT", confirm, f.owner, "", "", 200))
			if result["path_version"] != 2 {
				t.Errorf("confirm returned %+v", result)
			}
		})
	}
	confirmations.Wait()
	callLearning(t, f.router, "PUT", path+"/path-adjustments/"+competing.ID+"/confirm", f.owner, "", "", 409)
	home := f.home(t)
	updated := home.Goals[0]
	if home.TotalXP != 10 || updated.PathVersion != 2 || len(updated.Steps) != 3 ||
		updated.Steps[0].ID != root || !updated.Steps[0].Completed || updated.Steps[0].BranchCount != 2 ||
		!reflect.DeepEqual(updated.Milestones, []repository.PathDraftStep{repository.PathDraftStep(milestones[1])}) {
		t.Fatalf("extended goal: %+v, xp=%d", updated, home.TotalXP)
	}
	location := payload[repository.BranchLocation](t, callLearning(t, f.router, "GET", path+"/branches/"+child.ID, f.owner, "", "", 200))
	if !reflect.DeepEqual(location, child) {
		t.Fatalf("extension changed a branch location: %+v", location)
	}
	second := updated.Steps[1].ID
	retiredBranch := payload[repository.BranchLocation](t, callLearning(t, f.router, "POST", branches(second), f.owner,
		`{"question":"取消后还有哪些信号？"}`, "will-be-retired", 201))
	adjust := payload[repository.PathAdjustment](t, callLearning(t, f.router, "POST", path+"/path-adjustments", f.owner,
		adjustmentBody("改成进程退出练习", 2), "", 201))
	callLearning(t, f.router, "PUT", path+"/path-adjustments/"+adjust.ID+"/confirm", f.owner, "", "", 200)
	versions := payload[struct{ Versions []repository.PathVersion }](t, callLearning(t, f.router, "GET", path+"/path-versions", f.owner, "", "", 200))
	if versions.Versions[0].Steps[1].ID == second || versions.Versions[1].Steps[1].ID != second || versions.Versions[1].Steps[1].BranchCount != 1 {
		t.Fatalf("historical branch missing from retired stage: %+v", versions)
	}
	callLearning(t, f.router, "GET", path+"/branches/"+retiredBranch.ID, f.owner, "", "", 200)
}
