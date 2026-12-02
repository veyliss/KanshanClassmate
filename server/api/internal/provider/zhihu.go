package provider

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"html"
	"net/url"
	"regexp"
	"strings"
	"time"

	"kanshan.local/api/internal/zhihu"
)

type Source struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Excerpt  string `json:"excerpt"`
	URL      string `json:"url"`
	Provider string `json:"provider"`
}

func (c *Client) Search(ctx context.Context, query string) ([]Source, error) {
	if c == nil {
		return nil, &Error{"zhihu_not_configured", "知乎检索尚未配置，请在服务端设置 Access Secret。"}
	}
	client, err := zhihu.New(zhihu.Config{
		BaseURL: c.ZhihuBaseURL, AccessSecret: c.ZhihuSecret,
		Timeout: 15 * time.Second, HTTPClient: c.HTTPClient,
	})
	if err != nil {
		return nil, searchError(err)
	}
	result, err := client.SearchZhihu(ctx, zhihu.SearchOptions{Query: query, Count: 5})
	if err != nil {
		return nil, searchError(err)
	}
	sources := make([]Source, 0, len(result.Items))
	seen := make(map[string]bool)
	for _, item := range result.Items {
		u, err := url.Parse(item.URL)
		if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
			continue
		}
		host := strings.ToLower(u.Hostname())
		if host != "zhihu.com" && !strings.HasSuffix(host, ".zhihu.com") {
			continue
		}
		title := strings.TrimSpace(plainText(item.Title))
		if title == "" || seen[item.URL] {
			continue
		}
		seen[item.URL] = true
		hash := sha256.Sum256([]byte(item.URL))
		sources = append(sources, Source{
			ID: hex.EncodeToString(hash[:]), Title: title, Excerpt: plainText(item.ContentText),
			URL: item.URL, Provider: "zhihu",
		})
	}
	if len(result.Items) > 0 && len(sources) == 0 {
		return nil, &Error{"zhihu_invalid_response", "知乎检索结果缺少有效的原文来源。"}
	}
	return sources, nil
}

func searchError(err error) error {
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
