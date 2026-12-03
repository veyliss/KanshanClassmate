package handler

import (
	"encoding/json"
	"net/http"
	"net/url"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"kanshan.local/api/internal/provider"
	"kanshan.local/api/internal/repository"
)

func TestKnowledgeCardsThroughRouter(t *testing.T) {
	db, err := repository.OpenSQLite(t.Context(), filepath.Join(t.TempDir(), "cards.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	router := NewRouter(db, nil)
	for _, request := range []struct{ method, path, body string }{
		{http.MethodGet, "/knowledge-cards", ""},
		{http.MethodPost, "/knowledge-cards", `{}`},
		{http.MethodGet, "/knowledge-cards/missing", ""},
		{http.MethodDelete, "/knowledge-cards/missing", ""},
	} {
		response := callLearning(t, router, request.method, request.path, nil, request.body, "", http.StatusUnauthorized)
		if response.Header().Get("Cache-Control") != "no-store" || payload[map[string]string](t, response)["code"] != "unauthorized" {
			t.Fatal("knowledge card route bypassed session middleware")
		}
	}
	login := func() (string, *http.Cookie) {
		response := callLearning(t, router, http.MethodPost, "/session", nil, "", "", http.StatusOK)
		return payload[map[string]string](t, response)["user_id"], response.Result().Cookies()[0]
	}
	ownerID, owner := login()
	otherID, other := login()
	goal := func(userID, key string) *repository.Goal {
		t.Helper()
		item, err := repository.CreateGoal(t.Context(), db, userID, key, "学习 "+key, []repository.Step{
			{Title: "理解 " + key, Description: "说明概念"},
			{Title: "练习", Description: "完成例子"},
			{Title: "检验", Description: "解释结果"},
		})
		if err != nil {
			t.Fatal(err)
		}
		return item
	}
	firstGoal, secondGoal, foreignGoal := goal(ownerID, "并发"), goal(ownerID, "函数"), goal(otherID, "他人目标")
	reply := func(userID string, goal *repository.Goal, key, status, content string, sources []provider.Source) repository.ChatRound {
		t.Helper()
		round, err := repository.StartReply(t.Context(), db, userID, goal.ConversationID, key, "请解释这个知识点", goal.Steps[0].ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(sources) > 0 {
			if err := repository.SaveChatSources(t.Context(), db, round.Reply.ID, sources); err != nil {
				t.Fatal(err)
			}
		}
		round.Reply.Content, round.Reply.Status, round.Reply.Sources = content, status, sources
		round.Reply.State = "idle"
		if status == "streaming" {
			if _, err := db.ExecContext(t.Context(), "UPDATE messages SET content=? WHERE id=?", content, round.Reply.ID); err != nil {
				t.Fatal(err)
			}
		} else if err := repository.FinishReply(t.Context(), db, userID, round.Reply, nil); err != nil {
			t.Fatal(err)
		}
		return round
	}
	sources := []provider.Source{{Title: "Channel 的同步机制", Excerpt: "理解发送与接收", URL: "https://www.zhihu.com/question/123", Provider: "zhihu"}}
	completed := reply(ownerID, firstGoal, "completed", "completed", "通过 Channel 传递数据。\n\n先观察发送和接收的顺序。", sources)
	second := reply(ownerID, secondGoal, "second", "completed", "函数可以封装一次计算。", nil)
	if _, err := db.ExecContext(t.Context(), "UPDATE messages SET step_id=NULL WHERE id=?", second.Reply.ID); err != nil {
		t.Fatal(err)
	}
	foreign := reply(otherID, foreignGoal, "foreign", "completed", "这是其他用户的回答。", nil)
	failed := reply(ownerID, firstGoal, "failed", "failed", "尚未完成的回答", nil)
	empty := reply(ownerID, firstGoal, "empty", "completed", "", nil)
	blank := reply(ownerID, firstGoal, "blank", "completed", " \n\t\u3000", nil)
	streaming := reply(ownerID, firstGoal, "streaming", "streaming", "仍在生成的回答", nil)
	saveBody := func(messageID string) string {
		data, err := json.Marshal(map[string]string{"message_id": messageID})
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	for _, messageID := range []string{completed.UserMessageID, failed.Reply.ID, empty.Reply.ID, blank.Reply.ID, streaming.Reply.ID, foreign.Reply.ID, "missing"} {
		response := callLearning(t, router, http.MethodPost, "/knowledge-cards", owner, saveBody(messageID), "", http.StatusNotFound)
		if payload[map[string]string](t, response)["code"] != "not_found" {
			t.Fatal("non-saveable message did not use the shared not_found error")
		}
	}
	save := func(cookie *http.Cookie, messageID string) repository.KnowledgeCard {
		t.Helper()
		return payload[repository.KnowledgeCard](t, callLearning(t, router, http.MethodPost, "/knowledge-cards", cookie, saveBody(messageID), "", http.StatusCreated))
	}
	card := save(owner, completed.Reply.ID)
	if card.ID == "" || card.MessageID != completed.Reply.ID || card.GoalID != firstGoal.ID || card.StepID != firstGoal.Steps[0].ID || card.Title != firstGoal.Steps[0].Title || card.Content != completed.Reply.Content || card.Excerpt == "" || !reflect.DeepEqual(card.Sources, sources) {
		t.Fatalf("saved card lost original message or sources: %+v", card)
	}
	if _, err := time.Parse(time.RFC3339, card.CreatedAt); err != nil {
		t.Fatalf("invalid card timestamp: %v", err)
	}
	if replay := save(owner, completed.Reply.ID); !reflect.DeepEqual(replay, card) {
		t.Fatalf("retry changed the saved card: %+v vs %+v", replay, card)
	}
	secondCard, foreignCard := save(owner, second.Reply.ID), save(other, foreign.Reply.ID)
	list := func(cookie *http.Cookie, goalID string) []repository.KnowledgeCardSummary {
		t.Helper()
		path := "/knowledge-cards"
		if goalID != "" {
			path += "?goal_id=" + url.QueryEscape(goalID)
		}
		return payload[[]repository.KnowledgeCardSummary](t, callLearning(t, router, http.MethodGet, path, cookie, "", "", http.StatusOK))
	}
	if items := list(owner, ""); len(items) != 2 || items[0].ID != secondCard.ID || items[1].ID != card.ID {
		t.Fatalf("unexpected card list: %+v", items)
	}
	if items := list(owner, firstGoal.ID); len(items) != 1 || items[0].ID != card.ID {
		t.Fatalf("goal filter returned other cards: %+v", items)
	}
	summaries := payload[[]map[string]json.RawMessage](t, callLearning(t, router, http.MethodGet, "/knowledge-cards?goal_id="+url.QueryEscape(secondGoal.ID), owner, "", "", http.StatusOK))
	if len(summaries) != 1 {
		t.Fatalf("missing legacy message summary: %+v", summaries)
	}
	for _, absent := range []string{"step_id", "content", "sources"} {
		if _, exists := summaries[0][absent]; exists {
			t.Fatalf("summary unexpectedly includes %s", absent)
		}
	}
	for _, filter := range []string{foreignGoal.ID, "missing"} {
		if items := list(owner, filter); items == nil || len(items) != 0 {
			t.Fatalf("foreign or missing goal did not return []: %+v", items)
		}
	}
	if items := list(other, firstGoal.ID); items == nil || len(items) != 0 {
		t.Fatalf("goal filter exposed another user's cards: %+v", items)
	}
	path := "/knowledge-cards/" + card.ID
	read := payload[repository.KnowledgeCard](t, callLearning(t, router, http.MethodGet, path, owner, "", "", http.StatusOK))
	if !reflect.DeepEqual(read, card) {
		t.Fatalf("detail changed saved card: %+v", read)
	}
	for _, foreignPath := range []string{path, "/knowledge-cards/missing"} {
		callLearning(t, router, http.MethodGet, foreignPath, other, "", "", http.StatusNotFound)
	}
	callLearning(t, router, http.MethodGet, "/knowledge-cards/"+foreignCard.ID, owner, "", "", http.StatusNotFound)
	callLearning(t, router, http.MethodPost, "/knowledge-cards", other, saveBody(completed.Reply.ID), "", http.StatusNotFound)
	callLearning(t, router, http.MethodDelete, path, other, "", "", http.StatusNoContent)
	callLearning(t, router, http.MethodGet, path, owner, "", "", http.StatusOK)
	for range 2 {
		response := callLearning(t, router, http.MethodDelete, path, owner, "", "", http.StatusNoContent)
		if response.Body.Len() != 0 {
			t.Fatal("delete response must not contain a body")
		}
	}
	callLearning(t, router, http.MethodGet, path, owner, "", "", http.StatusNotFound)
	history := payload[[]repository.ChatMessage](t, callLearning(t, router, http.MethodGet, "/conversations/"+firstGoal.ConversationID+"/messages", owner, "", "", http.StatusOK))
	if len(history) == 0 || history[1].ID != completed.Reply.ID || history[1].Content != completed.Reply.Content || !reflect.DeepEqual(history[1].Sources, sources) {
		t.Fatal("deleting a card altered its original conversation")
	}
}

func TestKnowledgeCardSaveRejectsInvalidJSON(t *testing.T) {
	db, err := repository.OpenSQLite(t.Context(), filepath.Join(t.TempDir(), "validation.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	router := NewRouter(db, nil)
	cookie := callLearning(t, router, http.MethodPost, "/session", nil, "", "", http.StatusOK).Result().Cookies()[0]
	for _, body := range []string{
		``, `{`, `{}`, `null`, `[]`, `{"message_id":null}`, `{"message_id":42}`, `{"message_id":" \t"}`,
		`{"message_id":"id","user_id":"other"}`, `{"message_id":"id"} {}`, `{"message_id":"id"} trailing`,
		`{"message_id":"` + strings.Repeat("x", 16<<10) + `"}`,
	} {
		response := callLearning(t, router, http.MethodPost, "/knowledge-cards", cookie, body, "", http.StatusBadRequest)
		if payload[map[string]string](t, response)["code"] != "invalid_request" {
			t.Fatal("invalid JSON did not use the shared invalid_request error")
		}
	}
}
