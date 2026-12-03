// Package zhihu provides explicitly invoked tools for the Zhihu open platform.
package zhihu

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const DefaultBaseURL = "https://developer.zhihu.com"

type Config struct {
	BaseURL       string
	AccessSecret  string
	Model         string
	Timeout       time.Duration
	UploadTimeout time.Duration
	HTTPClient    *http.Client
}

type ConfigSummary struct {
	BaseURL              string `json:"base_url"`
	Model                string `json:"model"`
	TimeoutSeconds       int64  `json:"timeout_seconds"`
	UploadTimeoutSeconds int64  `json:"upload_timeout_seconds"`
	Configured           bool   `json:"configured"`
}

type Client struct {
	config Config
	http   http.Client
}

type Error struct {
	Code         string
	Message      string
	HTTPStatus   int
	BusinessCode int
	cause        error
}

func (e *Error) Error() string { return e.Message }
func (e *Error) Unwrap() error { return e.cause }

func ConfigFromEnv() (Config, error) {
	config := Config{
		BaseURL: os.Getenv("ZHIHU_BASE_URL"), AccessSecret: os.Getenv("ZHIHU_ACCESS_SECRET"),
		Model: os.Getenv("ZHIHU_ZHIDA_MODEL"),
	}
	for key, target := range map[string]*time.Duration{
		"ZHIHU_TIMEOUT": &config.Timeout, "ZHIHU_UPLOAD_TIMEOUT": &config.UploadTimeout,
	} {
		if value := os.Getenv(key); value != "" {
			duration, err := time.ParseDuration(value)
			if err != nil || duration <= 0 {
				return Config{}, &Error{Code: "invalid_config", Message: key + " 应为正的时长，例如 90s。"}
			}
			*target = duration
		}
	}
	return config, nil
}

func FromEnv() (*Client, error) {
	config, err := ConfigFromEnv()
	if err != nil {
		return nil, err
	}
	return New(config)
}

func New(config Config) (*Client, error) {
	if config.BaseURL == "" {
		config.BaseURL = DefaultBaseURL
	}
	// Accept the previous content-only base URL while moving all tools to one root.
	config.BaseURL = strings.TrimSuffix(strings.TrimRight(config.BaseURL, "/"), "/api/v1/content")
	u, err := url.Parse(config.BaseURL)
	if err != nil || u == nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		(u.Scheme != "https" && u.Scheme != "http") {
		return nil, &Error{Code: "invalid_config", Message: "知乎接口地址应为有效的 HTTP 或 HTTPS 根地址。"}
	}
	config.AccessSecret = strings.TrimSpace(config.AccessSecret)
	if config.Model == "" {
		config.Model = ModelFast
	}
	if !validModel(config.Model) {
		return nil, &Error{Code: "invalid_config", Message: "知乎直答模型档位无效。"}
	}
	if config.Timeout < 0 || config.UploadTimeout < 0 {
		return nil, &Error{Code: "invalid_config", Message: "知乎接口超时应为正的时长。"}
	}
	if config.Timeout == 0 {
		config.Timeout = 90 * time.Second
	}
	if config.UploadTimeout == 0 {
		config.UploadTimeout = 200 * time.Second
	}
	client := &Client{config: config}
	if config.HTTPClient != nil {
		client.http = *config.HTTPClient
	}
	client.http.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
	return client, nil
}

func (c *Client) Summary() ConfigSummary {
	return ConfigSummary{
		BaseURL: c.config.BaseURL, Model: c.config.Model,
		TimeoutSeconds: int64(c.config.Timeout / time.Second), UploadTimeoutSeconds: int64(c.config.UploadTimeout / time.Second),
		Configured: c.config.AccessSecret != "",
	}
}

func (c *Client) request(ctx context.Context, method, path string, query url.Values, body io.Reader) (*http.Request, error) {
	if c.config.AccessSecret == "" {
		return nil, &Error{Code: "not_configured", Message: "请在服务端配置 ZHIHU_ACCESS_SECRET。"}
	}
	u, _ := url.Parse(c.config.BaseURL)
	u.Path = strings.TrimRight(u.Path, "/") + path
	u.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, &Error{Code: "invalid_request", Message: "无法构造知乎接口请求。"}
	}
	req.Header.Set("Authorization", "Bearer "+c.config.AccessSecret)
	req.Header.Set("X-Request-Timestamp", strconv.FormatInt(time.Now().Unix(), 10))
	req.Header.Set("Content-Type", "application/json")
	return req, nil
}

func (c *Client) do(req *http.Request) (*http.Response, error) {
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, &Error{Code: "unavailable", Message: "知乎接口连接失败或已取消，请按需重试。", cause: err}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close()
		var body struct {
			Code int
		}
		// Some endpoints carry the precise quota or task error in a non-2xx envelope.
		readErr := decodeJSON(req.Context(), resp.Body, &body)
		problem := responseError(resp.StatusCode, body.Code)
		if errors.Is(readErr, context.Canceled) || errors.Is(readErr, context.DeadlineExceeded) {
			problem.cause = readErr
		}
		return nil, problem
	}
	return resp, nil
}

func responseError(status, code int) *Error {
	result := &Error{Code: "unavailable", Message: "知乎接口暂时不可用。", HTTPStatus: status, BusinessCode: code}
	mappedCode := code
	if mappedCode == 0 {
		switch status {
		case http.StatusBadRequest:
			mappedCode = 10001
		case http.StatusUnauthorized, http.StatusForbidden:
			mappedCode = 20001
		case http.StatusTooManyRequests:
			mappedCode = 30001
		case http.StatusPaymentRequired:
			mappedCode = 30002
		case http.StatusConflict:
			mappedCode = 40001
		case http.StatusNotFound:
			mappedCode = 40004
		}
	}
	switch mappedCode {
	case 10001:
		result.Code, result.Message = "invalid_request", "知乎接口请求参数无效。"
	case 20001:
		result.Code, result.Message = "auth_failed", "知乎接口认证失败或该账号没有此项能力权限。"
	case 30001:
		result.Code, result.Message = "rate_limited", "知乎接口调用频率受限，请稍后重试。"
	case 30002:
		result.Code, result.Message = "quota_exhausted", "知乎接口额度不足。"
	case 40001:
		result.Code, result.Message = "idempotency_conflict", "该知乎任务幂等键已用于其他参数。"
	case 40002, 40004:
		result.Code, result.Message = "not_found", "知乎资源不存在、已过期或无法访问。"
	case 40003, 40005:
		result.Code, result.Message = "in_progress", "已有知乎任务正在处理，请按需查询任务状态。"
	case 40006:
		result.Code, result.Message = "parse_failed", "知乎文件解析失败。"
	}
	return result
}

func decodeJSON(ctx context.Context, r io.Reader, value any) error {
	limited := &io.LimitedReader{R: r, N: (4 << 20) + 1}
	decoder := json.NewDecoder(limited)
	if err := decoder.Decode(value); err != nil {
		return responseReadError(ctx, err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF || limited.N == 0 {
		return responseReadError(ctx, err)
	}
	return nil
}

func responseReadError(ctx context.Context, err error) error {
	cause := ctx.Err()
	if cause == nil {
		if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			return invalidResponse()
		}
		cause = err
	}
	return &Error{Code: "unavailable", Message: "知乎接口读取已取消或超时，请按需重试。", cause: cause}
}

func invalidResponse() *Error {
	return &Error{Code: "invalid_response", Message: "知乎接口返回的数据不完整或格式无法识别。"}
}

func decodeEnvelope(ctx context.Context, r io.Reader, out any) error {
	var envelope struct {
		Code *int
		Data json.RawMessage
	}
	if err := decodeJSON(ctx, r, &envelope); err != nil {
		return err
	}
	if envelope.Code == nil {
		return invalidResponse()
	}
	if *envelope.Code != 0 {
		return responseError(http.StatusOK, *envelope.Code)
	}
	if len(envelope.Data) == 0 || bytes.Equal(bytes.TrimSpace(envelope.Data), []byte("null")) || json.Unmarshal(envelope.Data, out) != nil {
		return invalidResponse()
	}
	return nil
}

func (c *Client) envelope(ctx context.Context, method, path string, query url.Values, body, out any) error {
	return c.envelopeKey(ctx, method, path, query, body, out, "")
}

func (c *Client) envelopeKey(ctx context.Context, method, path string, query url.Values, body, out any, key string) error {
	if len(key) > 128 || strings.ContainsAny(key, "\r\n\x00") {
		return &Error{Code: "invalid_request", Message: "知乎任务幂等键无效。"}
	}
	var data []byte
	var err error
	if body != nil {
		data, err = json.Marshal(body)
		if err != nil {
			return &Error{Code: "invalid_request", Message: "知乎请求内容无法编码。"}
		}
	}
	ctx, cancel := context.WithTimeout(ctx, c.config.Timeout)
	defer cancel()
	req, err := c.request(ctx, method, path, query, bytes.NewReader(data))
	if err != nil {
		return err
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	resp, err := c.do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return decodeEnvelope(ctx, resp.Body, out)
}
