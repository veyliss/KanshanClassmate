package provider

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"kanshan.local/api/internal/zhihu"
)

const knowledgeSearchRoute = "/api/v1/knowledge/search"

func TestTeachingKnowledgeBaseConfig(t *testing.T) {
	for _, value := range []string{"", "  ", "[]"} {
		bases, err := parseTeachingKnowledgeBases(value)
		if err != nil || len(bases) != 0 {
			t.Fatalf("parse empty config: %+v %v", bases, err)
		}
	}
	for _, invalid := range []string{
		`null`, `{"id":"1001"}`, `[{"id":1001,"name":"Go","keywords":["go"]}]`,
		`[{"id":"abc","name":"Go","keywords":["go"]}]`,
		`[{"id":"1001","name":" ","keywords":["go"]}]`,
		`[{"id":"1001","name":"Go","keywords":[" "]}]`,
		`[{"id":"1001","name":"Go","keywords":["go"]},{"id":"1001","name":"Go","keywords":["channel"]}]`,
		`[{"id":"1001","name":"Go","keywords":["channel"],"document_urls":{"doc-1":"https://localhost/private"}}]`,
		`[{"id":"1001","name":"Go","keywords":["channel"],"document_urls":{"":"https://go.dev/ref/spec"}}]`,
	} {
		if bases, err := parseTeachingKnowledgeBases(invalid); err == nil || len(bases) != 0 {
			t.Errorf("accepted invalid config %s: %+v %v", invalid, bases, err)
		}
	}
	t.Setenv("ZHIHU_TEACHING_KNOWLEDGE_BASES", `[{"id":"1001","name":" Go 并发专题 ","keywords":["Go "," Channel "]},{"id":"2001","name":"数据库","keywords":[" 数据库  索引 "]}]`)
	client := FromEnv()
	for _, tc := range []struct {
		topic string
		ids   []string
	}{
		{topic: "学Go语言 CHANNEL", ids: []string{"1001"}},
		{topic: "Django MongoDB"},
		{topic: "CHANNEL 和数据库   索引", ids: []string{"1001", "2001"}},
	} {
		var ids []string
		for _, base := range selectTeachingKnowledgeBases(client.teachingKnowledgeBases, SourceSearchOptions{KnowledgeTopic: tc.topic}) {
			ids = append(ids, base.ID)
		}
		if !slices.Equal(ids, tc.ids) {
			t.Errorf("selected %v for %q, want %v", ids, tc.topic, tc.ids)
		}
	}
	if got := client.teachingKnowledgeBases[0].Name; got != "Go 并发专题" {
		t.Fatalf("unexpected name %q", got)
	}
}

func TestKnowledgeSourceUsesConfiguredPublicOriginalForItsDocument(t *testing.T) {
	const original = "https://go.dev/ref/spec#Channel_types"
	const upstream = "https://www.zhihu.com/document/1?utm_source=library"
	target, err := parseTeachingKnowledgeBases(`[{"id":"1001","name":"Go 专题","keywords":["Channel"],"document_urls":{"doc-1":"` + original + `"}}]`)
	if err != nil || len(target) != 1 {
		t.Fatalf("document URL config: %v", err)
	}
	for _, test := range []struct {
		name, documentID, upstreamURL, wantURL string
	}{
		{name: "configured original for uploaded document", documentID: "doc-1", wantURL: original},
		{name: "upstream link for a document without an ID", upstreamURL: upstream, wantURL: upstream},
		{name: "different document ID retains upstream link", documentID: "doc-2", upstreamURL: upstream, wantURL: upstream},
	} {
		t.Run(test.name, func(t *testing.T) {
			source, key := knowledgeSource(zhihu.KnowledgeMatch{
				KnowledgeBaseID: "1001", RecallContentID: test.documentID, DocName: "<em>Go Channel 笔记</em>",
				Content: []string{"发送等待接收。"}, OriginURL: test.upstreamURL,
			}, target[0])
			if key == "" || source.URL != test.wantURL || source.Title != "Go Channel 笔记" || source.Excerpt != "发送等待接收。" || source.KnowledgeBase != target[0].Name {
				t.Fatalf("unexpected attributed document: %+v", source)
			}
		})
	}
}

func TestSearchSourcesAddsAttributedKnowledgeSources(t *testing.T) {
	const original = "https://www.zhihu.com/q/1?utm_source=library#section"
	client := &Client{
		ZhihuBaseURL: "https://search.example.org", ZhihuSecret: "test-secret",
		teachingKnowledgeBases: []teachingKnowledgeBase{
			{ID: "1001", Name: "Go 并发专题", Keywords: []string{"channel"}},
			{ID: "2001", Name: "其他专题", Keywords: []string{"python"}},
		},
		HTTPClient: &http.Client{Transport: sourceSearchTransport(func(r *http.Request) (*http.Response, error) {
			var body string
			switch r.URL.Path {
			case zhihuSearchRoute:
				body = threeZhihuSources
			case knowledgeSearchRoute:
				var options zhihu.KnowledgeSearchOptions
				if err := json.NewDecoder(r.Body).Decode(&options); err != nil || r.Method != http.MethodPost ||
					options.Query != "Go 并发" || options.Limit != knowledgeSearchLimit || len(options.RecallScopes) != 0 ||
					!slices.Equal(options.KnowledgeBaseIDs, []string{"1001"}) {
					t.Errorf("unexpected knowledge request: %s %v %v", r.Method, options, err)
				}
				if deadline, ok := r.Context().Deadline(); !ok || time.Until(deadline) > knowledgeSearchTimeout {
					t.Errorf("missing knowledge search timeout: %v", deadline)
				}
				body = `{"Code":0,"Data":{"Items":[
					{"KnowledgeBaseID":"2001","DocName":"不相关文档","Content":["不应显示"]},
					{"KnowledgeBaseID":"1001","DocName":"<em>Channel 实验笔记</em>","RecallContentID":"doc-1",
					 "OriginUrl":"` + original + `","Content":["第一段","","第二段","第三段","第四段"]},
					{"KnowledgeBaseID":"1001","DocName":"重复文档","RecallContentID":"doc-1","Content":["重复"]},
					{"KnowledgeBaseID":"1001","DocName":"无原文的课件","Content":["独立资料片段"]},
					{"KnowledgeBaseID":"1001","DocName":"无效链接的课件","Content":["有片段"],"OriginUrl":"https://localhost/private"},
					{"KnowledgeBaseID":"1001","DocName":"空白文档","Content":["   "]}
				]}}`
			default:
				t.Errorf("unexpected path %s", r.URL.Path)
				body = emptySearch
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
		})},
	}
	sources, err := client.SearchSources(t.Context(), SourceSearchOptions{Query: "Go 并发", KnowledgeTopic: "学 Go Channel"})
	if err != nil || len(sources) != 5 {
		t.Fatalf("sources: %+v %v", sources, err)
	}
	if got := sources[0]; got.Title != "Channel 实验笔记" || got.Excerpt != "第一段\n\n第二段\n\n第三段" ||
		got.URL != original || got.KnowledgeBase != "Go 并发专题" || got.Provider != "zhihu" {
		t.Errorf("wrong attributed source: %+v", got)
	}
	if sources[1].Title != "Goroutine" || sources[2].Title != "Mutex" {
		t.Errorf("public sources changed order: %+v", sources[:3])
	}
	for _, source := range sources[3:] {
		if source.URL != "" || source.KnowledgeBase != "Go 并发专题" || source.Excerpt == "" {
			t.Errorf("wrong provenance for unlinked source: %+v", source)
		}
	}
	if excerpt := knowledgeExcerpt([]string{strings.Repeat("课", knowledgeExcerptLimit+25), "后续段落"}); !utf8.ValidString(excerpt) || utf8.RuneCountInString(excerpt) != knowledgeExcerptLimit {
		t.Errorf("invalid excerpt rune count %d", utf8.RuneCountInString(excerpt))
	}
}

func TestSearchSourcesUsesAvailableEvidenceAfterRouteFailure(t *testing.T) {
	const failure = `{"Code":90001}`
	const course = `{"Code":0,"Data":{"Items":[{"KnowledgeBaseID":"1001","DocName":"专题笔记","Content":["相关片段"]}]}}`
	for _, tc := range []struct {
		name, public, knowledge string
		options                 SourceSearchOptions
		wantKnowledgeCalls      int32
		wantTitles              []string
	}{
		{
			name: "keep public on knowledge failure", public: threeZhihuSources, knowledge: failure,
			options:            SourceSearchOptions{Query: "Go 并发", KnowledgeTopic: "Channel"},
			wantKnowledgeCalls: 1, wantTitles: []string{"Channel", "Goroutine", "Mutex"},
		},
		{
			name: "keep knowledge on public failure", public: failure, knowledge: course,
			options:            SourceSearchOptions{Query: "Go 并发", KnowledgeTopic: "Channel"},
			wantKnowledgeCalls: 1, wantTitles: []string{"专题笔记"},
		},
		{
			name: "explicit Zhihu only", public: threeZhihuSources, knowledge: course,
			options:    SourceSearchOptions{Query: "Go 并发", KnowledgeTopic: "Channel", ZhihuOnly: true},
			wantTitles: []string{"Channel", "Goroutine", "Mutex"},
		},
		{
			name: "untagged lesson does not recall a base from query alone", public: threeZhihuSources, knowledge: course,
			options:    SourceSearchOptions{Query: "Channel", KnowledgeTopic: "Python"},
			wantTitles: []string{"Channel", "Goroutine", "Mutex"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var knowledgeCalls atomic.Int32
			client := &Client{
				ZhihuBaseURL: "https://search.example.org", ZhihuSecret: "test-secret",
				teachingKnowledgeBases: []teachingKnowledgeBase{{ID: "1001", Name: "Go 并发专题", Keywords: []string{"channel"}}},
				HTTPClient: &http.Client{Transport: sourceSearchTransport(func(r *http.Request) (*http.Response, error) {
					var body string
					switch r.URL.Path {
					case zhihuSearchRoute:
						body = tc.public
					case knowledgeSearchRoute:
						knowledgeCalls.Add(1)
						body = tc.knowledge
					default:
						t.Errorf("unexpected path %s", r.URL.Path)
						body = emptySearch
					}
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
				})},
			}
			sources, err := client.SearchSources(t.Context(), tc.options)
			var titles []string
			for _, source := range sources {
				titles = append(titles, source.Title)
			}
			if err != nil || !slices.Equal(titles, tc.wantTitles) || knowledgeCalls.Load() != tc.wantKnowledgeCalls {
				t.Fatalf("titles %v, knowledge calls %v, error %v", titles, knowledgeCalls.Load(), err)
			}
		})
	}
}
