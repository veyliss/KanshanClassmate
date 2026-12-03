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

type GoalPlan struct {
	Steps      []Step `json:"steps"`
	Milestones []Step `json:"pending_milestones,omitempty"`
}

func (c *Client) Plan(ctx context.Context, title string) (GoalPlan, error) {
	const instructions = `你是看山同学的学习规划师。按目标范围、学习顺序和可独立检验的学习成果安排阶段。
短目标可以只有一个阶段。长期目标按所需成果展开，每个阶段有明确的完成标准。用户明确指定正整数的阶段数时，按其指定数量安排。
每阶段涵盖一个可完成任务，说明要学的内容和如何检查学会。对于范围很大的长期目标，可以只细化当前要学的一段，将后续成果按顺序放到 pending_milestones，暂不拆解它们。短目标、范围明确的目标或用户指定阶段数时，直接给出完整阶段列表。
用中文输出一个JSON对象，格式为{"steps":[{"title":"阶段标题","description":"学习内容与完成任务"}],"pending_milestones":[{"title":"后续成果","description":"成果达到的条件"}]}。title最多160字，description最多1200字。`
	resp, err := c.modelRequest(ctx, []Turn{
		{Role: "system", Content: instructions},
		{Role: "user", Content: title},
	}, false)
	if err != nil {
		return GoalPlan{}, err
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
		return GoalPlan{}, invalid
	}
	var plan GoalPlan
	if err := decodeLimited(strings.NewReader(result.Choices[0].Message.Content), &plan); err != nil || len(plan.Steps) == 0 {
		return GoalPlan{}, invalid
	}
	if !validateSteps(plan.Steps) || !validateSteps(plan.Milestones) {
		return GoalPlan{}, invalid
	}
	return plan, nil
}

func validateSteps(steps []Step) bool {
	for i := range steps {
		step := &steps[i]
		step.Title, step.Description = strings.TrimSpace(step.Title), strings.TrimSpace(step.Description)
		if step.Title == "" || step.Description == "" || utf8.RuneCountInString(step.Title) > 160 || utf8.RuneCountInString(step.Description) > 1200 {
			return false
		}
	}
	return true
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
