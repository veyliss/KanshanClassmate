package provider

import (
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	zhihuSearchRoute  = "/api/v1/content/zhihu_search"
	globalSearchRoute = "/api/v1/content/global_search"
	emptySearch       = `{"Code":0,"Data":{"Items":[]}}`
	singleZhihuSource = `{"Code":0,"Data":{"Items":[{"Title":"Channel","Url":"https://www.zhihu.com/q/1"}]}}`
	threeZhihuSources = `{"Code":0,"Data":{"Items":[
		{"Title":"Channel","Url":"https://www.zhihu.com/q/1"},
		{"Title":"Goroutine","Url":"https://www.zhihu.com/q/2"},
		{"Title":"Mutex","Url":"https://www.zhihu.com/q/3"}
	]}}`
	docsSource = `{"Code":0,"Data":{"Items":[{"Title":"Go docs","ContentText":"Language reference","Url":"https://go.dev/doc/"}]}}`
)

type sourceSearchTransport func(*http.Request) (*http.Response, error)

func (f sourceSearchTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func testSourceSearch(t *testing.T, primary, supplemental string) (*Client, *[]string) {
	t.Helper()
	var routes []string
	var deadline time.Time
	transport := sourceSearchTransport(func(r *http.Request) (*http.Response, error) {
		routes = append(routes, r.URL.Path)
		query := r.URL.Query()
		if r.Method != http.MethodGet || query.Get("Query") != "Go 并发" {
			t.Errorf("unexpected search request %s %s", r.Method, r.URL)
		}
		requestDeadline, hasDeadline := r.Context().Deadline()
		if !hasDeadline {
			t.Error("search request has no deadline")
		}
		var body string
		switch r.URL.Path {
		case zhihuSearchRoute:
			if query.Get("Count") != "10" {
				t.Errorf("Zhihu search count = %s, want 10", query.Get("Count"))
			}
			deadline = requestDeadline
			body = primary
		case globalSearchRoute:
			if query.Get("Count") != "5" || query.Get("SearchDB") != "all" {
				t.Errorf("unexpected global search query %s", query.Encode())
			}
			if !requestDeadline.Equal(deadline) {
				t.Error("global search should share the primary search deadline")
			}
			body = supplemental
		}
		if body == "" {
			t.Errorf("unexpected search route %s", r.URL.Path)
			return nil, errors.New("unexpected search route")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	return &Client{
		ZhihuBaseURL: "https://search.example.org", ZhihuSecret: "test-secret",
		HTTPClient: &http.Client{Transport: transport},
	}, &routes
}

func TestSearchSourcesUsesGlobalSearchOnlyWhenNeeded(t *testing.T) {
	for _, tc := range []struct {
		name, primary         string
		zhihuOnly, includeWeb bool
		wantWeb               bool
		wantSources           int
	}{
		{name: "enough Zhihu results", primary: threeZhihuSources, wantSources: 3},
		{name: "sparse Zhihu results", primary: singleZhihuSource, wantWeb: true, wantSources: 2},
		{name: "official docs requested", primary: threeZhihuSources, includeWeb: true, wantWeb: true, wantSources: 4},
		{name: "Zhihu sources requested", primary: singleZhihuSource, zhihuOnly: true, includeWeb: true, wantSources: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, routes := testSourceSearch(t, tc.primary, docsSource)
			sources, err := client.SearchSources(t.Context(), SourceSearchOptions{Query: "Go 并发", ZhihuOnly: tc.zhihuOnly, IncludeWeb: tc.includeWeb})
			if err != nil || len(sources) != tc.wantSources {
				t.Fatalf("got %d sources, want %d, error: %v", len(sources), tc.wantSources, err)
			}
			wantRoutes := []string{zhihuSearchRoute}
			if tc.wantWeb {
				wantRoutes = append(wantRoutes, globalSearchRoute)
			}
			if !slices.Equal(*routes, wantRoutes) {
				t.Fatalf("searched %v, want %v", *routes, wantRoutes)
			}
		})
	}
}

func TestSearchSourcesDeduplicatesUsableOriginalLinksAcrossRoutes(t *testing.T) {
	client, routes := testSourceSearch(t, `{"Code":0,"Data":{"Items":[
		{"Title":"<em>Go 并发</em>","ContentText":"<em>并发</em> &amp; 通信","Url":"https://WWW.ZHIHU.COM/q/1?id=42&utm_source=people#section"},
		{"Title":"Duplicate","Url":"https://www.zhihu.com./q/1?id=42&utm_medium=share"},
		{"Title":"External in the Zhihu route","Url":"https://go.dev/incorrect-route"},
		{"Title":"<em></em>","Url":"https://www.zhihu.com/q/2"}
	]}}`, `{"Code":0,"Data":{"Items":[
		{"Title":"Duplicate across routes","Url":"https://www.zhihu.com/q/1?id=42&UTM_MEDIUM=docs#source"},
		{"Title":"Different query parameter","Url":"https://www.zhihu.com/q/1?id=43"},
		{"Title":"Go reference","ContentText":"Language reference","Url":"https://go.dev/doc/"},
		{"Title":"Internationalized publisher","Url":"https://例子.example./指南"},
		{"Title":"Unsafe URL","Url":"https://docs.example.org:443/guide"}
	]}}`)
	sources, err := client.SearchSources(t.Context(), SourceSearchOptions{Query: "Go 并发"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(*routes, []string{zhihuSearchRoute, globalSearchRoute}) {
		t.Fatalf("sparse usable results should trigger global search, got %v", *routes)
	}
	wantURLs := []string{
		"https://WWW.ZHIHU.COM/q/1?id=42&utm_source=people#section",
		"https://www.zhihu.com/q/1?id=43",
		"https://go.dev/doc/",
		"https://例子.example./指南",
	}
	var urls []string
	for _, source := range sources {
		urls = append(urls, source.URL)
		if source.Provider != "zhihu" || source.ID == "" {
			t.Errorf("missing provider metadata: %+v", source)
		}
	}
	if !slices.Equal(urls, wantURLs) {
		t.Fatalf("original URLs = %v, want %v", urls, wantURLs)
	}
	if sources[0].Title != "Go 并发" || sources[0].Excerpt != "并发 & 通信" || sources[2].Excerpt != "Language reference" {
		t.Errorf("original source titles or excerpts lost: %+v", sources)
	}
}

func TestSearchSourcesDistinguishesPartialFailuresAndEmptyResults(t *testing.T) {
	for _, tc := range []struct {
		name, primary, supplemental, wantError string
		wantSources                            int
		wantWeb                                bool
	}{
		{name: "global quota with evidence", primary: singleZhihuSource, supplemental: `{"Code":30001}`, wantSources: 1, wantWeb: true},
		{name: "global quota without evidence", primary: emptySearch, supplemental: `{"Code":30001}`, wantError: "zhihu_rate_limited", wantWeb: true},
		{name: "primary authentication failure", primary: `{"Code":20001}`, wantError: "zhihu_auth_failed"},
		{name: "primary malformed response", primary: `{"Code":0,"Data":{}}`, wantError: "zhihu_invalid_response"},
		{name: "both searches empty", primary: emptySearch, supplemental: emptySearch, wantWeb: true},
		{name: "all returned sources discarded", primary: emptySearch, supplemental: `{"Code":0,"Data":{"Items":[{"Title":"Missing source URL"}]}}`, wantError: "zhihu_invalid_response", wantWeb: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, routes := testSourceSearch(t, tc.primary, tc.supplemental)
			sources, err := client.SearchSources(t.Context(), SourceSearchOptions{Query: "Go 并发"})
			if tc.wantError == "" {
				if err != nil || sources == nil || len(sources) != tc.wantSources {
					t.Fatalf("got sources %v, want %d, error: %v", sources, tc.wantSources, err)
				}
			} else {
				var problem *Error
				if !errors.As(err, &problem) || problem.Code != tc.wantError {
					t.Fatalf("got error %v, want %s", err, tc.wantError)
				}
			}
			wantRoutes := []string{zhihuSearchRoute}
			if tc.wantWeb {
				wantRoutes = append(wantRoutes, globalSearchRoute)
			}
			if !slices.Equal(*routes, wantRoutes) {
				t.Fatalf("searched %v, want %v", *routes, wantRoutes)
			}
		})
	}
}

func TestTeachingSearchFillsWeakSourceCoverageAndRanksOriginals(t *testing.T) {
	const (
		query       = "CSS position sticky"
		weakPrimary = `{"Code":0,"Data":{"Items":[
			{"Title":"CSS Grid 布局目录","Url":"https://www.zhihu.com/q/11"},
			{"Title":"浏览器基础","Url":"https://www.zhihu.com/q/12"},
			{"Title":"CSS position sticky 中文详解","ContentText":"CSS sticky 的定位行为","Url":"https://www.zhihu.com/q/13"}
		]}}`
		supplement = `{"Code":0,"Data":{"Items":[
			{"Title":"CSS position sticky 中文详解","Url":"https://developer.mozilla.org.example.net/css/sticky"},
			{"Title":"CSS position","ContentText":"sticky positioning","Url":"https://developer.mozilla.org/en-US/docs/Web/CSS/position#sticky"},
			{"Title":"重复","Url":"https://www.zhihu.com/q/13?utm_source=mock"}
		]}}`
		zhihuOriginal = "https://www.zhihu.com/q/13"
		mdnOriginal   = "https://developer.mozilla.org/en-US/docs/Web/CSS/position#sticky"
	)
	for _, test := range []struct {
		name, first, webQuery, hostFilter string
		onlyZhihu, official               bool
	}{
		{name: "three usable links with weak topic coverage", first: zhihuOriginal, webQuery: query},
		{name: "brief asks for official docs", first: mdnOriginal, webQuery: query, hostFilter: `host=="developer.mozilla.org" OR host=="www.w3.org" OR host=="drafts.csswg.org"`, official: true},
		{name: "explicit Zhihu scope", first: zhihuOriginal, onlyZhihu: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			var routes []string
			client := &Client{
				ZhihuBaseURL: "https://search.example.org", ZhihuSecret: "test-secret",
				HTTPClient: &http.Client{Transport: sourceSearchTransport(func(r *http.Request) (*http.Response, error) {
					routes = append(routes, r.URL.Path)
					text, limit, wantQuery, wantFilter := weakPrimary, "10", query, ""
					switch r.URL.Path {
					case zhihuSearchRoute:
					case globalSearchRoute:
						text, limit, wantQuery, wantFilter = supplement, "5", test.webQuery, test.hostFilter
					default:
						t.Fatalf("unexpected route %s", r.URL.Path)
					}
					if params := r.URL.Query(); params.Get("Count") != limit || params.Get("Query") != wantQuery || params.Get("Filter") != wantFilter {
						t.Errorf("unexpected search parameters %v, count %s, query %s, filter %s", params, limit, wantQuery, wantFilter)
					}
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(text))}, nil
				})},
			}
			sources, err := client.SearchSources(t.Context(), SourceSearchOptions{
				Query: query, RankByRelevance: true, ZhihuOnly: test.onlyZhihu, PreferOfficial: test.official,
			})
			wantRoutes, wantCount := []string{zhihuSearchRoute}, 3
			if test.webQuery != "" {
				wantRoutes, wantCount = append(wantRoutes, globalSearchRoute), 5
			}
			if err != nil || len(sources) != wantCount || sources[0].URL != test.first || !slices.Equal(routes, wantRoutes) {
				t.Fatalf("sources=%+v, routes=%v, err=%v", sources, routes, err)
			}
		})
	}
}

func TestDocumentationFilterKeepsFrameworkQueriesOpen(t *testing.T) {
	for _, query := range []string{"Tailwind CSS position sticky", "Django Python ORM", "摄影快门速度"} {
		if filter := documentationFilter(query); filter != "" {
			t.Errorf("query %q should search without host restrictions, got %s", query, filter)
		}
	}
}

func TestSourceURLKeyRejectsUnsafeOriginalLinks(t *testing.T) {
	for _, raw := range []string{
		"http://www.zhihu.com/q/1", "https://user@go.dev/", "https://@go.dev/", "https://go.dev:443/", "https://go.dev:/",
		"https://127.0.0.1/", "https://0x7f.0.0.0x1/", "https://[::1]/", "https://localhost/", "https://dev.localhost/",
		"https://docs.local/", "https://kb.internal/", "https://docs.test/", "https://docs.invalid/", "https://go.dev\\docs", "https://go.dev/some guide",
	} {
		if got := sourceURLKey(raw, false); got != "" {
			t.Errorf("accepted invalid source link %q as %q", raw, got)
		}
	}
}
