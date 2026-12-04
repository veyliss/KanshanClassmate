package handler

import (
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"testing"

	"kanshan.local/api/internal/provider"
	"kanshan.local/api/internal/repository"
)

func TestLearningNotesThroughRouter(t *testing.T) {
	f := newPathFixture(t, nil)
	root := f.goal.Steps[0].ID
	base := "/goals/" + f.goal.ID
	node := func(id string) string { return base + "/steps/" + id }
	notePath := func(id string) string { return node(id) + "/note" }
	call := func(method, path string, data any, status int) *httptest.ResponseRecorder {
		t.Helper()
		body := ""
		if data != nil {
			raw, err := json.Marshal(data)
			if err != nil {
				t.Fatal(err)
			}
			body = string(raw)
		}
		return callLearning(t, f.router, method, path, f.owner, body, "", status)
	}
	read := func(id string) repository.LearningNote {
		return payload[repository.LearningNote](t, call("GET", notePath(id), nil, 200))
	}
	edit := func(id, content string, version int64, status int) *httptest.ResponseRecorder {
		return call("PUT", notePath(id), repository.NoteEdit{Content: content, Revision: version}, status)
	}

	if note := read(root); note.Content != "" || note.Revision != 0 || note.Excerpts == nil {
		t.Fatalf("empty note: %+v", note)
	}
	callLearning(t, f.router, "GET", notePath(root), nil, "", "", 401)
	callLearning(t, f.router, "GET", notePath(root), f.other, "", "", 404)
	callLearning(t, f.router, "PUT", notePath(root), f.other, `{"content":"其他用户","revision":0}`, "", 404)
	callLearning(t, f.router, "PUT", notePath(root), f.owner, `{"revision":0}`, "", 400)
	rootEdit := payload[repository.NoteEdit](t, edit(root, "# 主线记录", 0, 200))
	if rootEdit.Revision != 1 || payload[repository.NoteEdit](t, edit(root, rootEdit.Content, 0, 200)) != rootEdit {
		t.Fatal("same-body retries must return the saved revision")
	}
	edit(root, "过期修改", 0, 409)

	makeBranch := func(parent, key string) string {
		return payload[repository.BranchLocation](t, callLearning(t, f.router, "POST", node(parent)+"/branches", f.owner,
			`{"question":"看看发送端的细节"}`, key, 201)).ID
	}
	parent := makeBranch(root, "parent")
	child := makeBranch(parent, "nested")
	if note := read(child); note.Content != "" || note.Revision != 0 {
		t.Fatalf("branch inherited mainline body: %+v", note)
	}
	const takeaway = "用实验验证接收会阻塞。"
	edit(child, "我的结论\n"+takeaway+"\n另一个待查问题", 0, 200)

	round, err := repository.StartReply(t.Context(), f.db, f.ownerID, f.goal.ConversationID, "branch-talk", "发送时会阻塞吗？", child)
	if err != nil {
		t.Fatal(err)
	}
	selection := func(kind, id, text string, numbers ...int) map[string]any {
		return map[string]any{"kind": kind, "id": id, "text": text, "citation_numbers": numbers}
	}
	call("POST", notePath(child)+"/excerpts", selection("message", round.Reply.ID, "片段"), 404)
	item := payload[repository.NoteExcerpt](t, call("POST", notePath(child)+"/excerpts",
		selection("message", round.UserMessageID, "发送时会阻塞吗"), 200))
	if item.Origin.MessageID != round.UserMessageID || item.Origin.RootID != root || len(item.Citations) != 0 {
		t.Fatalf("question origin: %+v", item)
	}

	const support = "无缓冲通道需要发送与接收配合 [2]。"
	sources := []provider.Source{
		{Title: "背景", Excerpt: "相关介绍", URL: "https://www.zhihu.com/question/1", Provider: "zhihu"},
		{Title: "规范", Excerpt: "通道规范", URL: "https://go.dev/ref/spec#Channel_types", Provider: "zhihu", KnowledgeBase: "并发专题"},
	}
	if err := repository.SaveChatSources(t.Context(), f.db, round.Reply.ID, sources); err != nil {
		t.Fatal(err)
	}
	round.Reply.Status, round.Reply.State, round.Reply.Content = "completed", "idle", support+"\n再看一个例子。"
	if err := repository.FinishReply(t.Context(), f.db, f.ownerID, round.Reply, nil); err != nil {
		t.Fatal(err)
	}
	call("POST", notePath(child)+"/excerpts", selection("message", round.Reply.ID, "伪造摘录", 2), 400)
	call("POST", notePath(child)+"/excerpts", selection("message", round.Reply.ID, support, 3), 400)
	reply := payload[repository.NoteExcerpt](t, call("POST", notePath(child)+"/excerpts",
		selection("message", round.Reply.ID, support, 2), 200))
	if reply.Origin.MessageID != round.Reply.ID || !reflect.DeepEqual(reply.Citations, []repository.NoteCitation{{Number: 2, Source: sources[1]}}) {
		t.Fatalf("reply evidence: %+v", reply)
	}
	card := payload[repository.KnowledgeCard](t, call("POST", "/knowledge-cards", map[string]string{"message_id": round.Reply.ID}, 201))
	cardRequest := selection("card", card.ID, support, 2)
	cardEntry := payload[repository.NoteExcerpt](t, call("POST", notePath(child)+"/excerpts", cardRequest, 200))
	if cardEntry.Origin.CardID != card.ID || cardEntry.Origin.MessageID != round.Reply.ID ||
		!reflect.DeepEqual(cardEntry.Citations, reply.Citations) ||
		!reflect.DeepEqual(payload[repository.NoteExcerpt](t, call("POST", notePath(child)+"/excerpts", cardRequest, 200)), cardEntry) {
		t.Fatalf("card entry: %+v", cardEntry)
	}
	callLearning(t, f.router, "DELETE", "/knowledge-cards/"+card.ID, f.owner, "", "", 204)

	bodyItem := payload[repository.NoteExcerpt](t, call("POST", notePath(child)+"/carry", map[string]string{"text": takeaway}, 200))
	if bodyItem.Text != takeaway || bodyItem.Origin.NodeID != child || bodyItem.Origin.RootID != root ||
		bodyItem.Origin.Kind != "branch" || bodyItem.Origin.ExcerptID != "" {
		t.Fatalf("carry from branch body: %+v", bodyItem)
	}
	transfer := map[string]any{"excerpt_id": cardEntry.ID, "text": "发送与接收配合 [2]", "citation_numbers": []int{2}}
	call("POST", notePath(root)+"/carry", transfer, 400)
	call("POST", notePath(parent)+"/carry", transfer, 404)
	callLearning(t, f.router, "POST", notePath(child)+"/carry", f.other, `{"text":"用实验验证接收会阻塞。"}`, "", 404)
	carried := payload[repository.NoteExcerpt](t, call("POST", notePath(child)+"/carry", transfer, 200))
	if !reflect.DeepEqual(carried.Citations, reply.Citations) || carried.Origin.NodeID != child || carried.Origin.ExcerptID != cardEntry.ID ||
		payload[repository.NoteExcerpt](t, call("POST", notePath(child)+"/carry", transfer, 200)).ID != carried.ID {
		t.Fatalf("carry evidence: %+v", carried)
	}
	if note := read(child); len(note.Excerpts) != 3 || !reflect.DeepEqual(note.Excerpts[2], cardEntry) {
		t.Fatalf("branch lost excerpt when card was deleted: %+v", note)
	}
	if note := read(parent); note.Content != "" || len(note.Excerpts) != 0 {
		t.Fatalf("nested branch wrote to intermediate parent: %+v", note)
	}
	expectedEntries := []repository.NoteExcerpt{bodyItem, carried}
	if note := read(root); note.NoteEdit != rootEdit || !reflect.DeepEqual(note.Excerpts, expectedEntries) {
		t.Fatalf("mainline note changed unexpectedly: %+v", note)
	}

	draft := payload[repository.PathAdjustment](t, callLearning(t, f.router, "POST", base+"/path-adjustments", f.owner,
		adjustmentBody("改为新的练习", 1), "", 201))
	callLearning(t, f.router, "PUT", base+"/path-adjustments/"+draft.ID+"/confirm", f.owner, "", "", 200)
	history := f.versions(t)
	if history[0].Steps[0].ID == root || history[1].Steps[0].ID != root {
		t.Fatalf("expected a historical root: %+v", history)
	}
	if note := read(history[0].Steps[0].ID); note.Content != "" || len(note.Excerpts) != 0 {
		t.Fatalf("new stage absorbed prior note: %+v", note)
	}
	if note := read(root); note.NoteEdit != rootEdit || !reflect.DeepEqual(note.Excerpts, expectedEntries) {
		t.Fatalf("historical note changed: %+v", note)
	}

	// A legacy snapshot has the same deduplication key and can gain its link
	// when the same selection is carried again.
	if _, err := f.db.ExecContext(t.Context(), `UPDATE learning_note_excerpts
		SET snapshot=json_remove(snapshot,'$.origin.excerpt_id') WHERE id=?`, carried.ID); err != nil {
		t.Fatal(err)
	}
	if note := read(root); len(note.Excerpts) != 2 || note.Excerpts[1].Origin.ExcerptID != "" {
		t.Fatalf("could not read older carry snapshot: %+v", note)
	}
	restored := payload[repository.NoteExcerpt](t, call("POST", notePath(child)+"/carry", transfer, 200))
	if !reflect.DeepEqual(restored, carried) || len(read(root).Excerpts) != 2 {
		t.Fatalf("legacy retry inserted a duplicate or lost its back link: %+v", restored)
	}
	remove := "/excerpts/" + cardEntry.ID
	callLearning(t, f.router, "DELETE", notePath(child)+remove, nil, "", "", 401)
	callLearning(t, f.router, "DELETE", notePath(child)+remove, f.other, "", "", 204)
	call("DELETE", notePath(root)+remove, nil, 204)
	if len(read(child).Excerpts) != 3 {
		t.Fatal("another user or note was able to remove the excerpt")
	}
	call("DELETE", notePath(child)+remove, nil, 204)
	call("DELETE", notePath(child)+remove, nil, 204)
	if note := read(child); len(note.Excerpts) != 2 || note.Revision != 1 {
		t.Fatalf("removal affected another excerpt or the note text: %+v", note)
	}
	if note := read(root); note.NoteEdit != rootEdit || !reflect.DeepEqual(note.Excerpts, expectedEntries) {
		t.Fatalf("removing the origin affected the carried snapshot: %+v", note)
	}
}
