package provider

import (
	"context"
	"errors"
	"strings"
	"time"

	"kanshan.local/api/internal/zhihu"
)

const maxZhidaAnswerBytes = 256 << 10

func (c *Client) StreamZhida(ctx context.Context, question string, onText func(string) error) error {
	if c == nil {
		return &Error{"zhida_not_configured", "请在服务端配置知乎直答凭证。"}
	}
	var timeout time.Duration
	if value := strings.TrimSpace(c.zhidaTimeout); value != "" {
		var err error
		timeout, err = time.ParseDuration(value)
		if err != nil || timeout <= 0 {
			return &Error{"zhida_not_configured", "ZHIHU_TIMEOUT 应为正的时长，例如 90s。"}
		}
	}
	client, err := zhihu.New(zhihu.Config{
		BaseURL: c.ZhihuBaseURL, AccessSecret: c.ZhihuSecret, Model: strings.TrimSpace(c.ZhidaModel),
		Timeout: timeout, HTTPClient: c.HTTPClient,
	})
	if err != nil {
		return zhidaError(err)
	}
	answerBytes := 0
	err = client.ChatStream(ctx, zhihu.ChatRequest{Messages: []zhihu.Message{{Role: "user", Content: question}}}, func(chunk zhihu.ChatChunk) error {
		if len(chunk.Choices) == 0 {
			return nil
		}
		if len(chunk.Choices) != 1 || chunk.Choices[0].Index != 0 {
			return &Error{"zhida_invalid_response", "知乎直答返回了无法识别的回答。请重试。"}
		}
		text := chunk.Choices[0].Delta.Content
		if text == "" {
			return nil
		}
		answerBytes += len(text)
		if answerBytes > maxZhidaAnswerBytes {
			return &Error{"zhida_incomplete_response", "知乎直答内容超出长度限制。请尝试缩小问题范围。"}
		}
		return onText(text)
	})
	return zhidaError(err)
}

func zhidaError(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return &Error{"zhida_timeout", "知乎直答响应超时，请重试。"}
	}
	var upstream *zhihu.Error
	if errors.As(err, &upstream) {
		code := upstream.Code
		if code == "invalid_config" {
			code = "not_configured"
		}
		return &Error{"zhida_" + code, upstream.Message}
	}
	return err
}
