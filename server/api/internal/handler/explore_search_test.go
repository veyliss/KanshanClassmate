package handler

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"kanshan.local/api/internal/provider"
)

func TestExploreSearchUsesAuthenticatedZhihuSearch(t *testing.T) {
	const endpoint = "/explore/search"
	const original = "https://www.zhihu.com/question/123/answer/456"
	var calls int
	client := &provider.Client{
		ZhihuBaseURL: "https://zhihu.example.org", ZhihuSecret: "fixture-credential",
		HTTPClient: &http.Client{Transport: upstreamFixture(func(w http.ResponseWriter, r *http.Request) {
			calls++
			if r.Method != http.MethodGet || r.URL.Path != "/api/v1/content/zhihu_search" || r.URL.Query().Get("Count") != "10" {
				t.Fatalf("unexpected search request: %s %s", r.Method, r.URL)
			}
			switch r.URL.Query().Get("Query") {
			case "通道":
				fmt.Fprintf(w, `{"Code":0,"Data":{"Items":[
					{"Title":"<em>Go</em> 通道","ContentText":"基础用法","Url":%q},
					{"Title":"重复原文","Url":%q},
					{"Title":"站外来源","Url":"https://other.example.org/text"}
				]}}`, original, original+"?utm_source=test")
			case "没有结果":
				fmt.Fprint(w, `{"Code":0,"Data":{"Items":[]}}`)
			case "服务出错":
				w.WriteHeader(http.StatusTooManyRequests)
				fmt.Fprint(w, `{"Code":30001}`)
			default:
				t.Fatalf("unexpected query: %q", r.URL.Query().Get("Query"))
			}
		})},
	}
	router, session := zhidaFixture(t, client)
	callLearning(t, router, "POST", endpoint, nil, `{"query":"通道"}`, "", http.StatusUnauthorized)
	for _, invalid := range []string{`{"query":"  "}`, `{"query":3}`, `{"query":"通道","count":90}`, `{"query":"通道"}{}`,
		`{"query":"` + strings.Repeat("问", 201) + `"}`, `{"query":"通道"}` + strings.Repeat(" ", 8<<10)} {
		callLearning(t, router, "POST", endpoint, session, invalid, "", http.StatusBadRequest)
	}
	if calls != 0 {
		t.Fatalf("rejected inputs reached Zhihu %d times", calls)
	}

	response := callLearning(t, router, "POST", endpoint, session, `{"query":"  通道  "}`, "", http.StatusOK)
	sources := payload[struct{ Sources []provider.Source }](t, response).Sources
	if len(sources) != 1 || sources[0].Title != "Go 通道" || sources[0].Excerpt != "基础用法" || sources[0].URL != original {
		t.Fatalf("wrong search results: %+v", sources)
	}
	empty := callLearning(t, router, "POST", endpoint, session, `{"query":"没有结果"}`, "", http.StatusOK)
	if empty.Body.String() != `{"sources":[]}` {
		t.Fatalf("wrong empty response: %s", empty.Body.String())
	}
	failure := callLearning(t, router, "POST", endpoint, session, `{"query":"服务出错"}`, "", http.StatusServiceUnavailable)
	if payload[map[string]string](t, failure)["code"] != "zhihu_rate_limited" {
		t.Fatalf("wrong unavailable response: %s", failure.Body.String())
	}
}
