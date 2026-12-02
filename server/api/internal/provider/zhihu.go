package provider

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Source struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Excerpt  string `json:"excerpt"`
	URL      string `json:"url"`
	Provider string `json:"provider"`
}

func (c *Client) Search(ctx context.Context, query string) ([]Source, error) {
	if c == nil || c.ZhihuSecret == "" {
		return nil, &Error{"zhihu_not_configured", "知乎检索尚未配置，请在服务端设置 Access Secret。"}
	}
	base := c.ZhihuBaseURL
	if base == "" {
		base = "https://developer.zhihu.com/api/v1/content"
	}
	endpoint, err := serviceURL(base, "/zhihu_search")
	if err != nil {
		return nil, &Error{"zhihu_not_configured", "知乎检索地址配置无效。"}
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	u, _ := url.Parse(endpoint)
	values := u.Query()
	values.Set("Query", query)
	values.Set("Count", "5")
	u.RawQuery = values.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.ZhihuSecret)
	req.Header.Set("X-Request-Timestamp", strconv.FormatInt(time.Now().Unix(), 10))
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, &Error{"zhihu_unavailable", "知乎检索连接失败，请稍后重试。"}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, statusError("zhihu", resp.StatusCode)
	}
	var payload struct {
		Code *int
		Data *struct {
			Items []struct{ Title, ContentText, Url string }
		}
	}
	if err := decodeLimited(resp.Body, &payload); err != nil || payload.Code == nil {
		return nil, &Error{"zhihu_invalid_response", "知乎检索返回了无法识别的数据。"}
	}
	// The API uses its own business codes even on HTTP 200.
	switch *payload.Code {
	case 0:
	case 20001:
		return nil, statusError("zhihu", http.StatusUnauthorized)
	case 30001:
		return nil, statusError("zhihu", http.StatusTooManyRequests)
	default:
		return nil, statusError("zhihu", http.StatusServiceUnavailable)
	}
	if payload.Data == nil || payload.Data.Items == nil {
		return nil, &Error{"zhihu_invalid_response", "知乎检索返回了无法识别的数据。"}
	}
	sources := make([]Source, 0, len(payload.Data.Items))
	seen := make(map[string]bool)
	for _, item := range payload.Data.Items {
		u, err := url.Parse(item.Url)
		if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
			continue
		}
		host := strings.ToLower(u.Hostname())
		if host != "zhihu.com" && !strings.HasSuffix(host, ".zhihu.com") {
			continue
		}
		title := strings.TrimSpace(plainText(item.Title))
		if title == "" || seen[item.Url] {
			continue
		}
		seen[item.Url] = true
		hash := sha256.Sum256([]byte(item.Url))
		sources = append(sources, Source{
			ID: hex.EncodeToString(hash[:]), Title: title, Excerpt: plainText(item.ContentText),
			URL: item.Url, Provider: "zhihu",
		})
	}
	if len(payload.Data.Items) > 0 && len(sources) == 0 {
		return nil, &Error{"zhihu_invalid_response", "知乎检索结果缺少有效的原文来源。"}
	}
	return sources, nil
}

var markupTag = regexp.MustCompile(`</?[a-zA-Z][a-zA-Z0-9:_-]*(?:[[:space:]][^<>]*)?/?>`)

func plainText(value string) string {
	return html.UnescapeString(markupTag.ReplaceAllString(value, ""))
}
