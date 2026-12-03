package zhihu

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"mime"
	"net/http"
	"strings"
)

const (
	ModelFast     = "zhida-fast-1p5"
	ModelThinking = "zhida-thinking-1p5"
	ModelAgent    = "zhida-agent"
)

func validModel(model string) bool {
	return model == ModelFast || model == ModelThinking || model == ModelAgent
}

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ChatRequest struct {
	Model    string    `json:"model,omitempty"`
	Messages []Message `json:"messages"`
	Stream   bool      `json:"stream"`
}

type ChatMessage struct {
	Role             string `json:"role,omitempty"`
	Content          string `json:"content,omitempty"`
	ReasoningContent string `json:"reasoning_content,omitempty"`
}

type ChatChoice struct {
	Index        int         `json:"index"`
	Message      ChatMessage `json:"message"`
	FinishReason string      `json:"finish_reason"`
}

type ChatResponse struct {
	ID      string       `json:"id"`
	Object  string       `json:"object"`
	Created int64        `json:"created"`
	Model   string       `json:"model"`
	Choices []ChatChoice `json:"choices"`
}

type ChatChunk struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	Created int64  `json:"created"`
	Model   string `json:"model"`
	Choices []struct {
		Index        int         `json:"index"`
		Delta        ChatMessage `json:"delta"`
		FinishReason *string     `json:"finish_reason"`
	} `json:"choices"`
}

func (c *Client) chatRequest(ctx context.Context, input ChatRequest, stream bool) (*http.Response, error) {
	if input.Model == "" {
		input.Model = c.config.Model
	}
	input.Stream = stream
	if !validModel(input.Model) || len(input.Messages) == 0 {
		return nil, &Error{Code: "invalid_request", Message: "请提供有效的知乎直答档位和对话消息。"}
	}
	for _, message := range input.Messages {
		if strings.TrimSpace(message.Role) == "" || strings.TrimSpace(message.Content) == "" {
			return nil, &Error{Code: "invalid_request", Message: "直答消息的角色和内容应非空。"}
		}
	}
	body, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	req, err := c.request(ctx, http.MethodPost, "/v1/chat/completions", nil, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if stream {
		req.Header.Set("Accept", "text/event-stream")
	}
	return c.do(req)
}

func (c *Client) Chat(ctx context.Context, input ChatRequest) (*ChatResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, c.config.Timeout)
	defer cancel()
	resp, err := c.chatRequest(ctx, input, false)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var result ChatResponse
	if err = decodeJSON(ctx, resp.Body, &result); err != nil {
		return nil, err
	}
	if len(result.Choices) == 0 || result.ID == "" {
		return nil, invalidResponse()
	}
	for _, choice := range result.Choices {
		if choice.FinishReason != "stop" {
			return nil, &Error{Code: "incomplete_response", Message: "知乎直答未完整生成，请按需重试。"}
		}
		if strings.TrimSpace(choice.Message.Content) == "" {
			return nil, invalidResponse()
		}
	}
	return &result, nil
}

func (c *Client) ChatStream(ctx context.Context, input ChatRequest, onChunk func(ChatChunk) error) error {
	if onChunk == nil {
		return &Error{Code: "invalid_request", Message: "请提供直答流式结果的处理方法。"}
	}
	ctx, cancel := context.WithTimeout(ctx, c.config.Timeout)
	defer cancel()
	resp, err := c.chatRequest(ctx, input, true)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	contentType, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || contentType != "text/event-stream" {
		return invalidResponse()
	}
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	var lines []string
	frameSize, totalSize := 0, 0
	stopped, answered := false, false
	streamID := ""
	consume := func() (bool, error) {
		if len(lines) == 0 {
			return false, nil
		}
		data := strings.Join(lines, "\n")
		lines, frameSize = nil, 0
		if data == "[DONE]" {
			if !stopped || !answered {
				return false, invalidResponse()
			}
			return true, nil
		}
		var chunk ChatChunk
		var payload struct{ Error json.RawMessage }
		if json.Unmarshal([]byte(data), &payload) != nil || (len(payload.Error) > 0 && string(payload.Error) != "null") ||
			json.Unmarshal([]byte(data), &chunk) != nil || chunk.ID == "" {
			return false, invalidResponse()
		}
		if streamID != "" && streamID != chunk.ID {
			return false, invalidResponse()
		}
		streamID = chunk.ID
		for _, choice := range chunk.Choices {
			if stopped {
				return false, invalidResponse()
			}
			if strings.TrimSpace(choice.Delta.Content) != "" {
				answered = true
			}
			if choice.FinishReason != nil {
				if *choice.FinishReason != "stop" {
					return false, &Error{Code: "incomplete_response", Message: "知乎直答生成中断。"}
				}
				stopped = true
			}
		}
		return false, onChunk(chunk)
	}
	for scanner.Scan() {
		line := scanner.Text()
		totalSize += len(line)
		if totalSize > 8<<20 {
			return invalidResponse()
		}
		if line == "" {
			done, err := consume()
			if err != nil {
				return err
			}
			if done {
				return nil
			}
		} else if strings.HasPrefix(line, "data:") {
			frameSize += len(line)
			if frameSize > 1<<20 {
				return invalidResponse()
			}
			lines = append(lines, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return &Error{Code: "incomplete_response", Message: "知乎直答连接已中断，结果尚未完整返回。"}
}
