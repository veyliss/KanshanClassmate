package provider

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"html"
	"log"
	"net/url"
	"regexp"
	"strings"
	"time"

	"golang.org/x/net/idna"

	"kanshan.local/api/internal/zhihu"
)

const (
	sourceSearchTimeout = 15 * time.Second
	minimumZhihuSources = 3
)

type Source struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	Excerpt       string `json:"excerpt"`
	URL           string `json:"url"`
	Provider      string `json:"provider"`
	KnowledgeBase string `json:"knowledge_base,omitempty"`
}

type SourceSearchOptions struct {
	Query           string
	ZhihuOnly       bool
	IncludeWeb      bool
	KnowledgeTopic  string
	RankByRelevance bool
	PreferOfficial  bool
}

func (c *Client) Search(ctx context.Context, query string) ([]Source, error) {
	return c.SearchSources(ctx, SourceSearchOptions{Query: query, ZhihuOnly: true})
}

func (c *Client) SearchSources(ctx context.Context, options SourceSearchOptions) ([]Source, error) {
	client, err := c.zhihuSearchClient()
	if err != nil {
		return nil, err
	}
	searchCtx, cancel := context.WithTimeout(ctx, sourceSearchTimeout)
	defer cancel()

	var knowledgeResults chan []Source
	if selected := selectTeachingKnowledgeBases(c.teachingKnowledgeBases, options); len(selected) > 0 {
		knowledgeResults = make(chan []Source, 1)
		go func() {
			knowledgeResults <- searchKnowledgeSources(searchCtx, client, options.Query, selected)
		}()
	}

	var terms map[string]struct{}
	if options.RankByRelevance {
		terms = sourceSearchTerms(options.Query)
	}
	sources, publicErr := searchPublicSources(searchCtx, client, options, terms)
	if knowledgeResults != nil {
		select {
		case knowledge := <-knowledgeResults:
			sources = mergeKnowledgeSources(sources, knowledge)
		case <-ctx.Done():
			return nil, searchError(ctx.Err())
		}
	}
	if ctx.Err() != nil {
		return nil, searchError(ctx.Err())
	}
	if len(sources) > 0 {
		rankSources(sources, terms, options.PreferOfficial)
		return sources, nil
	}
	return sources, publicErr
}

func searchPublicSources(ctx context.Context, client *zhihu.Client, options SourceSearchOptions, terms map[string]struct{}) ([]Source, error) {
	started := time.Now()
	result, err := client.SearchZhihu(ctx, zhihu.SearchOptions{Query: options.Query, Count: 10})
	if err != nil {
		failure := searchError(err)
		logSourceSearch("zhihu_search", started, 0, 0, 0, failure)
		return nil, failure
	}
	seen := make(map[string]bool)
	returned := len(result.Items)
	sources := appendSearchSources(make([]Source, 0, returned), result.Items, seen, true)
	logSourceSearch("zhihu_search", started, returned, len(sources), len(sources), nil)

	relevant := len(sources)
	if len(terms) != 0 {
		relevant = 0
		for _, source := range sources {
			if _, matched := sourceRelevance(source, terms); matched {
				relevant++
			}
		}
	}
	fallback := "none"
	switch {
	case options.ZhihuOnly:
		fallback = "zhihu_only"
	case options.PreferOfficial:
		fallback = "official_requested"
	case options.IncludeWeb:
		fallback = "web_requested"
	case len(sources) < minimumZhihuSources:
		fallback = "few_usable"
	case relevant < minimumZhihuSources:
		fallback = "few_relevant"
	}
	if options.RankByRelevance {
		log.Printf("source_search fallback=%s zhihu_usable=%d zhihu_relevant=%d", fallback, len(sources), relevant)
	}
	if fallback != "none" && fallback != "zhihu_only" {
		started = time.Now()
		webOptions := zhihu.GlobalSearchOptions{Query: options.Query, Count: 5}
		if options.PreferOfficial {
			webOptions.Filter = documentationFilter(options.Query)
			if webOptions.Filter == "" && !strings.Contains(webOptions.Query, "官方文档") {
				webOptions.Query += " 官方文档"
			}
		}
		web, err := client.SearchGlobal(ctx, webOptions)
		if err != nil {
			failure := searchError(err)
			logSourceSearch("global_search", started, 0, 0, len(sources), failure)
			if len(sources) == 0 {
				return nil, failure
			}
			return sources, nil
		}
		before := len(sources)
		sources = appendSearchSources(sources, web.Items, seen, false)
		returned += len(web.Items)
		logSourceSearch("global_search", started, len(web.Items), len(sources)-before, len(sources), nil)
	}
	if returned > 0 && len(sources) == 0 {
		return nil, &Error{"zhihu_invalid_response", "知乎检索结果缺少有效的原文来源。"}
	}
	return sources, nil
}

func appendSearchSources(sources []Source, items []zhihu.SearchItem, seen map[string]bool, zhihuOnly bool) []Source {
	for _, item := range items {
		title := strings.TrimSpace(plainText(item.Title))
		key := sourceURLKey(item.URL, zhihuOnly)
		if title == "" || key == "" || seen[key] {
			continue
		}
		seen[key] = true
		hash := sha256.Sum256([]byte(item.URL))
		sources = append(sources, Source{
			ID: hex.EncodeToString(hash[:]), Title: title, Excerpt: plainText(item.ContentText),
			URL: item.URL, Provider: "zhihu",
		})
	}
	return sources
}

var sourceDNSHost = regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
var numericSourceLabel = regexp.MustCompile(`^(?:[0-9]+|0x[0-9a-f]*)$`)

func sourceURLKey(raw string, zhihuOnly bool) string {
	if strings.ContainsFunc(raw, func(r rune) bool { return r <= ' ' || r == 0x7f || r == '\\' }) {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Host != u.Hostname() {
		return ""
	}
	host, err := idna.Lookup.ToASCII(u.Host)
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if err != nil || len(host) > 253 || !sourceDNSHost.MatchString(host) {
		return ""
	}
	tld := host[strings.LastIndexByte(host, '.')+1:]
	switch tld {
	case "local", "localhost", "internal", "test", "invalid":
		return ""
	}
	if numericSourceLabel.MatchString(tld) || (zhihuOnly && host != "zhihu.com" && !strings.HasSuffix(host, ".zhihu.com")) {
		return ""
	}

	// Canonicalize the deduplication key only. Preserve the upstream URL for attribution.
	u.Host = host
	u.Fragment, u.RawFragment = "", ""
	u.ForceQuery = false
	if u.Path == "" {
		u.Path = "/"
	}
	parameters := strings.Split(u.RawQuery, "&")
	kept := parameters[:0]
	for _, parameter := range parameters {
		name, _, _ := strings.Cut(parameter, "=")
		decoded, err := url.QueryUnescape(name)
		if err != nil || !strings.HasPrefix(strings.ToLower(decoded), "utm_") {
			kept = append(kept, parameter)
		}
	}
	u.RawQuery = strings.Join(kept, "&")
	return u.String()
}

func logSourceSearch(route string, started time.Time, returned, usable, totalUsable int, failure *Error) {
	result := "ok"
	if failure != nil {
		result = failure.Code
	}
	log.Printf("source_search route=%s returned=%d usable=%d total_usable=%d elapsed_ms=%d result=%s", route, returned, usable, totalUsable, time.Since(started).Milliseconds(), result)
}

func searchError(err error) *Error {
	var upstream *zhihu.Error
	if errors.As(err, &upstream) {
		code := upstream.Code
		if code == "invalid_config" {
			code = "not_configured"
		}
		return &Error{Code: "zhihu_" + code, Message: upstream.Message}
	}
	return &Error{Code: "zhihu_unavailable", Message: "知乎检索暂时不可用，请稍后重试。"}
}

var markupTag = regexp.MustCompile(`</?[a-zA-Z][a-zA-Z0-9:_-]*(?:[[:space:]][^<>]*)?/?>`)

func plainText(value string) string {
	return html.UnescapeString(markupTag.ReplaceAllString(value, ""))
}
