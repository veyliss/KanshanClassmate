package zhihu

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestKnowledgeRequestsKeepOpaqueCursorAndLargeIDs(t *testing.T) {
	const baseID = "969570047710216200"
	const cursor = "next/opaque+cursor=="
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		switch r.URL.Path {
		case "/api/v1/knowledge/bases":
			if r.Method != http.MethodGet || r.URL.Query().Get("Scope") != "all" {
				t.Error("unexpected knowledge base request")
			}
			fmt.Fprint(w, `{"Code":0,"Data":{"Items":[{"KnowledgeBaseID":"`+baseID+`","Name":"知识库","UpdatedAt":1748355858}]}}`)
		case "/api/v1/knowledge/bases/" + baseID + "/items":
			if r.URL.Query().Get("Cursor") != cursor || r.URL.Query().Get("Limit") != "20" {
				t.Error("opaque cursor changed")
			}
			fmt.Fprint(w, `{"Code":0,"Data":{"Items":[],"HasMore":true,"NextCursor":"server-next"}}`)
		case "/api/v1/knowledge/search":
			if r.Method != http.MethodPost {
				t.Error("knowledge search must POST")
			}
			var body KnowledgeSearchOptions
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if body.Query != "查询" || !reflect.DeepEqual(body.KnowledgeBaseIDs, []string{baseID}) || !reflect.DeepEqual(body.RecallScopes, []string{"personal"}) || body.Limit != 10 {
				t.Errorf("unexpected knowledge search body: %+v", body)
			}
			fmt.Fprint(w, `{"Code":0,"Data":{"Items":[{"KnowledgeBaseID":"`+baseID+`","DocName":"手册","Content":["先读第一段","再读第二段"]}]}}`)
		default:
			t.Error("unexpected knowledge endpoint")
		}
	}))
	defer server.Close()
	client, err := New(Config{BaseURL: server.URL, AccessSecret: "local-test"})
	if err != nil {
		t.Fatal(err)
	}
	bases, err := client.KnowledgeBases(t.Context(), "")
	if err != nil || len(bases.Items) != 1 || bases.Items[0].KnowledgeBaseID != baseID {
		t.Fatalf("knowledge base ID lost: %+v %v", bases, err)
	}
	items, err := client.KnowledgeItems(t.Context(), baseID, cursor, 0)
	if err != nil || items.NextCursor != "server-next" {
		t.Fatalf("knowledge cursor lost: %+v %v", items, err)
	}
	matches, err := client.SearchKnowledge(t.Context(), KnowledgeSearchOptions{Query: "查询", KnowledgeBaseIDs: []string{baseID}, RecallScopes: []string{"personal"}})
	if err != nil || len(matches.Items) != 1 || !reflect.DeepEqual(matches.Items[0].Content, []string{"先读第一段", "再读第二段"}) {
		t.Fatalf("knowledge snippets lost: %+v %v", matches, err)
	}
	if calls != 3 {
		t.Fatalf("unexpected request count %d", calls)
	}
}

func TestKnowledgeOptionsAndPaginationFailures(t *testing.T) {
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		fmt.Fprint(w, `{"Code":0,"Data":{"Items":[],"HasMore":true}}`)
	}))
	defer server.Close()
	client, err := New(Config{BaseURL: server.URL, AccessSecret: "local-test"})
	if err != nil {
		t.Fatal(err)
	}
	for _, call := range []func() error{
		func() error { _, err := client.KnowledgeBases(t.Context(), "bad"); return err },
		func() error { _, err := client.KnowledgeItems(t.Context(), "123/path", "", 0); return err },
		func() error {
			_, err := client.SearchKnowledge(t.Context(), KnowledgeSearchOptions{Query: "查询"})
			return err
		},
		func() error {
			_, err := client.SearchKnowledge(t.Context(), KnowledgeSearchOptions{Query: "查询", RecallScopes: []string{"bad"}})
			return err
		},
	} {
		if err := call(); err == nil {
			t.Fatal("invalid knowledge options accepted")
		}
	}
	if calls != 0 {
		t.Fatal("invalid options reached upstream")
	}
	if _, err := client.KnowledgeItems(t.Context(), "123", "", 0); err == nil {
		t.Fatal("missing opaque cursor accepted")
	}
	if calls != 1 {
		t.Fatal("unexpected pagination retry")
	}
}
