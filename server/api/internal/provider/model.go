package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"mime"
	"strings"
	"unicode/utf8"
)

type Step struct {
	Title       string `json:"title"`
	Description string `json:"description"`
}

func (c *Client) Plan(ctx context.Context, title string) ([]Step, error) {
	resp, err := c.modelRequest(ctx, []Turn{
		{Role: "system", Content: "你是看山同学的学习规划师。根据用户目标制定循序渐进、可以实际完成的3到5个学习阶段。每阶段只涵盖一个可完成任务，说明要学的内容和如何检查学会。中文输出一个JSON对象，格式为{\"steps\":[{\"title\":\"阶段标题\",\"description\":\"学习内容与完成任务\"}]}。title最多160字，description最多1200字。"},
		{Role: "user", Content: title},
	}, false)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var result struct {
		Choices []struct {
			Message      struct{ Content string }
			FinishReason string `json:"finish_reason"`
		}
	}
	invalid := &Error{"model_invalid_response", "学习模型返回的计划不完整，请重新生成。"}
	if err := decodeLimited(resp.Body, &result); err != nil || len(result.Choices) == 0 || result.Choices[0].FinishReason != "stop" {
		return nil, invalid
	}
	var plan struct {
		Steps []Step `json:"steps"`
	}
	if err := decodeLimited(strings.NewReader(result.Choices[0].Message.Content), &plan); err != nil || len(plan.Steps) < 3 || len(plan.Steps) > 5 {
		return nil, invalid
	}
	for i := range plan.Steps {
		step := &plan.Steps[i]
		step.Title, step.Description = strings.TrimSpace(step.Title), strings.TrimSpace(step.Description)
		if step.Title == "" || step.Description == "" || utf8.RuneCountInString(step.Title) > 160 || utf8.RuneCountInString(step.Description) > 1200 {
			return nil, invalid
		}
	}
	return plan.Steps, nil
}

func (c *Client) Teach(ctx context.Context, turns []Turn, onText func(string) error) error {
	resp, err := c.modelRequest(ctx, turns, true)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	mediaType, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || mediaType != "text/event-stream" {
		return &Error{"model_invalid_response", "学习模型未返回流式回复。"}
	}
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	var lines []string
	var frameBytes int
	invalid := &Error{"model_invalid_response", "学习回复中断，请重试这一轮。"}
	var completed, receivedText bool
	var textSize int
	consume := func() (bool, error) {
		if len(lines) == 0 {
			return false, nil
		}
		data := strings.Join(lines, "\n")
		lines = nil
		frameBytes = 0
		if data == "[DONE]" {
			if !completed || !receivedText {
				return false, invalid
			}
			return true, nil
		}
		var chunk struct {
			Error   json.RawMessage
			Choices []struct {
				Delta        struct{ Content string }
				FinishReason *string `json:"finish_reason"`
			}
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			return false, invalid
		}
		if len(chunk.Error) != 0 && string(chunk.Error) != "null" {
			return false, invalid
		}
		// An optional final usage event has no choices. Once the only answer
		// has stopped, additional answer chunks cannot belong to that reply.
		if len(chunk.Choices) > 1 || (completed && len(chunk.Choices) > 0) {
			return false, invalid
		}
		for _, choice := range chunk.Choices {
			if choice.Delta.Content != "" {
				textSize += len(choice.Delta.Content)
				if textSize > 128<<10 {
					return false, invalid
				}
				receivedText = true
				if err := onText(choice.Delta.Content); err != nil {
					return false, err
				}
			}
			if choice.FinishReason != nil {
				if *choice.FinishReason != "stop" {
					return false, invalid
				}
				completed = true
			}
		}
		return false, nil
	}
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			done, err := consume()
			if err != nil {
				return err
			}
			if done {
				return nil
			}
		} else if strings.HasPrefix(line, "data:") {
			frameBytes += len(line)
			if frameBytes > 1<<20 {
				return invalid
			}
			lines = append(lines, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		}
	}
	return &Error{"model_invalid_response", "学习回复连接中断，请重试这一轮。"}
}
