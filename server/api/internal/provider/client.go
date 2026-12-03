package provider

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const deepSeekHost = "api.deepseek.com"

type Error struct {
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Message }

type Client struct {
	BaseURL                string
	APIKey                 string
	Model                  string
	ZhihuBaseURL           string
	ZhihuSecret            string
	ZhidaModel             string
	HTTPClient             *http.Client
	zhidaTimeout           string
	teachingKnowledgeBases []teachingKnowledgeBase
}

func FromEnv() *Client {
	client := &Client{
		BaseURL: os.Getenv("LLM_BASE_URL"), APIKey: os.Getenv("LLM_API_KEY"),
		Model: os.Getenv("LLM_MODEL"), ZhihuSecret: os.Getenv("ZHIHU_ACCESS_SECRET"),
		ZhihuBaseURL: os.Getenv("ZHIHU_BASE_URL"), ZhidaModel: os.Getenv("ZHIHU_ZHIDA_MODEL"),
		zhidaTimeout: os.Getenv("ZHIHU_TIMEOUT"),
	}
	bases, err := parseTeachingKnowledgeBases(os.Getenv("ZHIHU_TEACHING_KNOWLEDGE_BASES"))
	if err != nil {
		log.Print("ZHIHU_TEACHING_KNOWLEDGE_BASES invalid; teaching knowledge search disabled")
	}
	client.teachingKnowledgeBases = bases
	if key := strings.TrimSpace(os.Getenv("DEEPSEEK_API_KEY")); key != "" {
		client.BaseURL = "https://" + deepSeekHost
		client.APIKey = key
		client.Model = cmp.Or(strings.TrimSpace(os.Getenv("DEEPSEEK_MODEL")), "deepseek-flash")
	}
	return client
}

type Turn struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func (c *Client) modelRequest(ctx context.Context, turns []Turn, stream bool) (*http.Response, error) {
	if c == nil || strings.TrimSpace(c.APIKey) == "" || strings.TrimSpace(c.Model) == "" {
		return nil, &Error{"model_not_configured", "学习模型尚未配置，请在服务端设置 DEEPSEEK_API_KEY 或补齐 LLM_* 配置。"}
	}
	base := c.BaseURL
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	endpoint, err := serviceURL(base, "/chat/completions")
	if err != nil {
		return nil, &Error{"model_not_configured", "学习模型地址配置无效。"}
	}
	payload := map[string]any{"model": c.Model, "messages": turns, "stream": stream}
	if strings.EqualFold(endpoint.Hostname(), deepSeekHost) {
		payload["thinking"] = map[string]string{"type": "disabled"}
	}
	if !stream {
		payload["response_format"] = map[string]string{"type": "json_object"}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if stream {
		req.Header.Set("Accept", "text/event-stream")
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, &Error{"model_unavailable", "学习模型连接失败，请稍后重试。"}
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, statusError("model", resp.StatusCode)
	}
	return resp, nil
}

func (c *Client) httpClient() *http.Client {
	client := http.Client{Timeout: 90 * time.Second}
	if c.HTTPClient != nil {
		client = *c.HTTPClient
	}
	// Keep authenticated requests at the configured service, including when a custom transport is supplied.
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
	return &client
}

func serviceURL(base, path string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimRight(base, "/"))
	if err != nil || u == nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("invalid service URL")
	}
	u.Path = strings.TrimRight(u.Path, "/") + path
	return u, nil
}

func statusError(service string, status int) error {
	name := "学习模型"
	if service == "zhihu" {
		name = "知乎检索"
	}
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return &Error{service + "_auth_failed", name + "认证失败，请检查服务端凭证。"}
	case http.StatusPaymentRequired:
		return &Error{service + "_payment_required", name + "账户需要付费，请检查账户余额。"}
	case http.StatusTooManyRequests:
		return &Error{service + "_rate_limited", name + "调用额度或频率受限，请稍后重试。"}
	default:
		return &Error{service + "_unavailable", name + "暂时不可用，请稍后重试。"}
	}
}

func decodeLimited(r io.Reader, value any) error {
	limited := &io.LimitedReader{R: r, N: (2 << 20) + 1}
	decoder := json.NewDecoder(limited)
	if err := decoder.Decode(value); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF || limited.N == 0 {
		return errors.New("unexpected trailing response")
	}
	return nil
}
