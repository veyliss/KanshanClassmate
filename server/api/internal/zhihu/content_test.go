package zhihu

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"testing"
)

func TestContentRequestsPreserveDocumentedParameters(t *testing.T) {
	query := "Go & AI"
	for _, test := range []struct {
		name, path, data string
		query            url.Values
		call             func(context.Context, *Client) error
	}{
		{
			name: "zhihu search count clamp", path: "/api/v1/content/zhihu_search", data: `{"Items":[],"HasMore":false}`,
			query: url.Values{"Query": {query}, "Count": {"10"}},
			call: func(ctx context.Context, c *Client) error {
				_, err := c.SearchZhihu(ctx, SearchOptions{Query: query, Count: 99})
				return err
			},
		},
		{
			name: "global filters", path: "/api/v1/content/global_search", data: `{"Items":[],"HasMore":false}`,
			query: url.Values{"Query": {query}, "Count": {"10"}, "Filter": {`host=="example.com" AND publish_time>=123`}, "SearchDB": {"realtime"}},
			call: func(ctx context.Context, c *Client) error {
				_, err := c.SearchGlobal(ctx, GlobalSearchOptions{Query: query, Filter: `host=="example.com" AND publish_time>=123`, SearchDB: "realtime"})
				return err
			},
		},
		{
			name: "hot limit fallback", path: "/api/v1/content/hot_list", data: `{"Total":0,"Items":[]}`,
			query: url.Values{"Limit": {"30"}},
			call:  func(ctx context.Context, c *Client) error { _, err := c.HotTopics(ctx, 31); return err },
		},
		{
			name: "personal question recommendation", path: "/api/v1/user/question_recommendations", data: `{"Items":[]}`,
			query: url.Values{"Count": {"5"}},
			call: func(ctx context.Context, c *Client) error {
				_, err := c.RecommendQuestions(ctx, RecommendationOptions{})
				return err
			},
		},
		{
			name: "topic question recommendation", path: "/api/v1/user/question_recommendations", data: `{"Items":[]}`,
			query: url.Values{"Count": {"6"}, "Query": {query}},
			call: func(ctx context.Context, c *Client) error {
				_, err := c.RecommendQuestions(ctx, RecommendationOptions{Query: &query, Count: 6})
				return err
			},
		},
		{
			name: "answer cursor", path: "/api/v1/content/question_answers", data: `{"Items":[],"Paging":{"IsEnd":false,"NextOffset":9876543210}}`,
			query: url.Values{"QuestionUrl": {"https://www.zhihu.com/question/123?utm_source=openapi"}, "Offset": {"9876543200"}, "Limit": {"20"}},
			call: func(ctx context.Context, c *Client) error {
				got, err := c.QuestionAnswers(ctx, QuestionAnswersOptions{QuestionURL: "https://www.zhihu.com/question/123?utm_source=openapi", Offset: 9876543200})
				if err == nil && (got.Paging.NextOffset == nil || *got.Paging.NextOffset != 9876543210) {
					t.Error("next offset was lost")
				}
				return err
			},
		},
		{
			name: "quota capability groups", path: "/api/v1/quota", data: `[]`,
			query: url.Values{"APIIDs": {"zhida_openai,knowledge,tools"}},
			call: func(ctx context.Context, c *Client) error {
				_, err := c.Quota(ctx, []string{"zhida_openai", "knowledge", "tools"})
				return err
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != test.path || !reflect.DeepEqual(r.URL.Query(), test.query) {
					t.Errorf("unexpected content request: %s %s", r.Method, r.URL.String())
				}
				if r.Header.Get("Authorization") == "" || r.Header.Get("X-Request-Timestamp") == "" {
					t.Error("authentication headers missing")
				}
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, `{"Code":0,"Data":`+test.data+`}`)
			}))
			defer server.Close()
			client, err := New(Config{BaseURL: server.URL, AccessSecret: "local-test"})
			if err != nil {
				t.Fatal(err)
			}
			if err = test.call(t.Context(), client); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestQuestionPaginationDoesNotInventNextPage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"Code":0,"Data":{"Items":[],"Paging":{"IsEnd":false}}}`)
	}))
	defer server.Close()
	client, err := New(Config{BaseURL: server.URL, AccessSecret: "local-test"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.QuestionAnswers(t.Context(), QuestionAnswersOptions{QuestionURL: "https://www.zhihu.com/question/123"}); err == nil {
		t.Fatal("missing next offset accepted")
	}
}

func TestInvalidContentOptionsDoNotCallServer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("invalid options reached upstream") }))
	defer server.Close()
	client, err := New(Config{BaseURL: server.URL, AccessSecret: "local-test"})
	if err != nil {
		t.Fatal(err)
	}
	empty := " "
	for _, call := range []func() error{
		func() error { _, err := client.SearchZhihu(t.Context(), SearchOptions{}); return err },
		func() error {
			_, err := client.SearchGlobal(t.Context(), GlobalSearchOptions{Query: "x", SearchDB: "bad"})
			return err
		},
		func() error {
			_, err := client.RecommendQuestions(t.Context(), RecommendationOptions{Query: &empty})
			return err
		},
		func() error {
			_, err := client.QuestionAnswers(t.Context(), QuestionAnswersOptions{QuestionURL: "https://zhihu.com.evil.test/question/1"})
			return err
		},
		func() error { _, err := client.Quota(t.Context(), []string{"invalid"}); return err },
	} {
		if err := call(); err == nil {
			t.Fatal("invalid options accepted")
		}
	}
}

func TestSearchPreservesSourceMetadataAndExtensionCompatibility(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"Code": 0, "Data": map[string]any{
			"SearchHashId": "request-id", "HasMore": false, "EmptyReason": "", "NewField": true,
			"Items": []any{map[string]any{"Title": "标题", "ContentID": "969570047710216200", "ContentText": "<em>摘要</em>", "Url": "https://www.zhihu.com/question/1?utm_source=openapi", "EditTime": int64(1748355858)}},
		}})
	}))
	defer server.Close()
	client, err := New(Config{BaseURL: server.URL, AccessSecret: "local-test"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := client.SearchZhihu(t.Context(), SearchOptions{Query: "x"})
	if err != nil || len(got.Items) != 1 {
		t.Fatalf("search result unavailable: %v", err)
	}
	if got.Items[0].ContentID != "969570047710216200" || got.Items[0].ContentText != "<em>摘要</em>" || got.Items[0].URL != "https://www.zhihu.com/question/1?utm_source=openapi" {
		t.Fatal("source metadata altered")
	}
}
