package handler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"kanshan.local/api/internal/provider"
	"kanshan.local/api/internal/repository"
)

const hotTopicsPath = "/explore/hot-topics"

func TestHotTopicsPreservesRankAndOriginalURL(t *testing.T) {
	const first = "https://www.zhihu.com/question/123?utm_source=fixture#notes"
	const article = "https://zhuanlan.zhihu.com/p/789?show=1#text"
	var upstreamCalls int
	client := &provider.Client{
		ZhihuBaseURL: "https://zhihu.example.org", ZhihuSecret: "test-secret",
		HTTPClient: &http.Client{Transport: upstreamFixture(func(w http.ResponseWriter, r *http.Request) {
			upstreamCalls++
			timestamp, err := strconv.ParseInt(r.Header.Get("X-Request-Timestamp"), 10, 64)
			if r.Method != http.MethodGet || r.URL.Path != "/api/v1/content/hot_list" || r.URL.RawQuery != "Limit=10" ||
				r.Header.Get("Authorization") != "Bearer test-secret" || r.Header.Get("Content-Type") != "application/json" ||
				err != nil || time.Since(time.Unix(timestamp, 0)).Abs() > 5*time.Second {
				t.Fatalf("unexpected upstream request: %s %s", r.Method, r.URL)
			}
			if _, ok := r.Context().Deadline(); !ok {
				t.Fatal("hot-list upstream request has no deadline")
			}
			fmt.Fprintf(w, `{"Code":0,"Data":{"Items":[
				{"Title":"  <em>学习</em> &amp; 阅读  ","Url":%q,"Summary":"<strong>内容</strong>\n   摘要"},
				{"Title":"追踪参数重复","Url":"https://www.zhihu.com/question/123?utm_medium=new#other"},
				{"Title":"站外域名","Url":"https://www.zhihu.com.example.org/question/124"},
				{"Title":"非 HTTPS","Url":"http://www.zhihu.com/question/456"},
				{"Title":"带端口","Url":"https://www.zhihu.com:8080/question/123"},
				{"Title":"<em> </em>","Url":"https://www.zhihu.com/question/789"},
				{"Title":%q,"Url":%q,"Summary":%q},
				{"Title":"重复文章","Url":"https://zhuanlan.zhihu.com/p/789?show=1"},
				{"Title":"缺原文"},
				{"Title":"没有摘要","Url":"https://www.zhihu.com/question/901"},
				{"Title":"超出榜单上限","Url":"https://www.zhihu.com/question/999"}
			]}}`, first, strings.Repeat("学", 210), article, strings.Repeat("读", 410))
		})},
	}
	db, err := repository.OpenSQLite(t.Context(), filepath.Join(t.TempDir(), "hot_topics.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	router := NewRouter(db, client)
	callLearning(t, router, "GET", hotTopicsPath, nil, "", "", http.StatusUnauthorized)
	if upstreamCalls != 0 {
		t.Fatal("unauthorized hot-list request reached Zhihu")
	}
	var responseBody string
	for range 2 {
		session := callLearning(t, router, "POST", "/session", nil, "", "", http.StatusOK)
		cookie := session.Result().Cookies()[0]
		response := callLearning(t, router, "GET", hotTopicsPath+"?limit=99", cookie, "", "", http.StatusOK)
		if response.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("unexpected client cache policy: %s", response.Header().Get("Cache-Control"))
		}
		topics := payload[struct{ Topics []provider.HotTopic }](t, response).Topics
		if len(topics) != 3 {
			t.Fatalf("wrong hot topics: %+v", topics)
		}
		if topics[0].ID == "" || topics[0].Rank != 1 || topics[0].Title != "学习 & 阅读" || topics[0].URL != first || topics[0].Excerpt != "内容 摘要" {
			t.Fatalf("wrong first topic: %+v", topics[0])
		}
		if topics[1].ID == "" || topics[1].ID == topics[0].ID || topics[1].Rank != 7 || topics[1].URL != article ||
			topics[1].Title != strings.Repeat("学", 200) || topics[1].Excerpt != strings.Repeat("读", 400) {
			t.Fatalf("wrong bounded article: %+v", topics[1])
		}
		if topics[2].ID == "" || topics[2].Rank != 10 || topics[2].Excerpt != "" {
			t.Fatalf("wrong topic without excerpt: %+v", topics[2])
		}
		if responseBody != "" && responseBody != response.Body.String() {
			t.Fatal("a different session received a different cached public ranking")
		}
		responseBody = response.Body.String()
	}
	if upstreamCalls != 1 {
		t.Fatalf("hot-list cache made %d upstream requests", upstreamCalls)
	}
}

func TestHotTopicsFailuresAndSuccessfulEmptyResults(t *testing.T) {
	var upstreamCalls int
	client := &provider.Client{
		ZhihuBaseURL: "https://zhihu.example.org", ZhihuSecret: "test-secret",
		HTTPClient: &http.Client{Transport: upstreamFixture(func(w http.ResponseWriter, _ *http.Request) {
			upstreamCalls++
			switch upstreamCalls {
			case 1:
				w.WriteHeader(http.StatusTooManyRequests)
				fmt.Fprint(w, `{"Code":30001}`)
			case 2:
				fmt.Fprint(w, `{"Code":0,"Data":{}}`)
			default:
				fmt.Fprint(w, `{"Code":0,"Data":{"Items":[]}}`)
			}
		})},
	}
	db, err := repository.OpenSQLite(t.Context(), filepath.Join(t.TempDir(), "hot_topics.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	router := NewRouter(db, client)
	cookie := callLearning(t, router, "POST", "/session", nil, "", "", http.StatusOK).Result().Cookies()[0]
	for _, code := range []string{"zhihu_rate_limited", "zhihu_invalid_response"} {
		response := callLearning(t, router, "GET", hotTopicsPath, cookie, "", "", http.StatusServiceUnavailable)
		if got := payload[map[string]string](t, response)["code"]; got != code {
			t.Fatalf("error code: got %s, want %s", got, code)
		}
	}
	for range 2 {
		response := callLearning(t, router, "GET", hotTopicsPath, cookie, "", "", http.StatusOK)
		if response.Body.String() != `{"topics":[]}` {
			t.Fatalf("empty ranking: %s", response.Body.String())
		}
	}
	if upstreamCalls != 3 {
		t.Fatalf("expected failures to retry and valid empty ranking to cache, got %d calls", upstreamCalls)
	}
}

func TestHotTopicsExpiredCacheSharesSuccessfulRefresh(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var upstreamCalls atomic.Int32
	client := &provider.Client{
		ZhihuBaseURL: "https://zhihu.example.org", ZhihuSecret: "test-secret",
		HTTPClient: &http.Client{Transport: upstreamFixture(func(w http.ResponseWriter, r *http.Request) {
			if upstreamCalls.Add(1) == 1 {
				close(started)
			}
			select {
			case <-release:
				fmt.Fprint(w, `{"Code":0,"Data":{"Items":[{"Title":"更新后的榜单","Url":"https://www.zhihu.com/question/123"}]}}`)
			case <-r.Context().Done():
				w.WriteHeader(http.StatusGatewayTimeout)
			}
		})},
	}
	api := &hotTopicsAPI{
		client: client, gate: make(chan struct{}, 1), expires: time.Now().Add(-time.Minute),
		topics: []provider.HotTopic{{ID: "outdated", Title: "过期榜单"}},
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	const callers = 4
	type result struct {
		topics []provider.HotTopic
		err    error
	}
	results := make(chan result, callers)
	for range callers {
		go func() {
			topics, err := api.load(ctx)
			results <- result{topics: topics, err: err}
		}()
	}
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("expired cache did not start an upstream refresh")
	}
	canceled, stop := context.WithCancel(ctx)
	stop()
	if _, err := api.load(canceled); !errors.Is(err, context.Canceled) {
		t.Errorf("a canceled caller did not exit while the refresh was active: %v", err)
	}
	close(release)
	for range callers {
		got := <-results
		if got.err != nil || len(got.topics) != 1 || got.topics[0].Title != "更新后的榜单" {
			t.Errorf("cache returned a stale ranking or error: %+v", got)
		}
	}
	if got := upstreamCalls.Load(); got != 1 {
		t.Fatalf("concurrent refresh made %d upstream requests", got)
	}
}
