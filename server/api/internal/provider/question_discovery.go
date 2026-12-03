package provider

import (
	"context"
	"net/url"
	"regexp"
	"strings"

	"kanshan.local/api/internal/zhihu"
)

const (
	questionDiscoveryLimit = 5
	maxZhihuAnswerOffset   = 1<<53 - 1 // Largest exact integer representable in the Web client.
)

type ZhihuQuestion struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	URL   string `json:"url"`
}

type ZhihuAnswer struct {
	ID      string `json:"id"`
	Excerpt string `json:"excerpt"`
	URL     string `json:"url"`
}

type ZhihuAnswerPage struct {
	Answers    []ZhihuAnswer `json:"answers"`
	NextOffset *int64        `json:"next_offset"`
}

var zhihuQuestionID = regexp.MustCompile(`^[1-9][0-9]{0,19}$`)
var zhihuQuestionPath = regexp.MustCompile(`^/question/([1-9][0-9]{0,19})(?:/answer/([1-9][0-9]{0,19}))?/?$`)

func (c *Client) zhihuSearchClient() (*zhihu.Client, error) {
	if c == nil {
		return nil, &Error{"zhihu_not_configured", "知乎检索尚未配置，请在服务端设置 Access Secret。"}
	}
	client, err := zhihu.New(zhihu.Config{
		BaseURL: c.ZhihuBaseURL, AccessSecret: c.ZhihuSecret,
		Timeout: sourceSearchTimeout, HTTPClient: c.HTTPClient,
	})
	if err != nil {
		return nil, searchError(err)
	}
	return client, nil
}

func (c *Client) RecommendZhihuQuestions(ctx context.Context, topic string) ([]ZhihuQuestion, error) {
	client, err := c.zhihuSearchClient()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, sourceSearchTimeout)
	defer cancel()
	result, err := client.RecommendQuestions(ctx, zhihu.RecommendationOptions{Query: &topic, Count: questionDiscoveryLimit})
	if err != nil {
		return nil, searchError(err)
	}
	questions := make([]ZhihuQuestion, 0, questionDiscoveryLimit)
	seen := make(map[string]bool)
	for _, item := range result.Items[:min(len(result.Items), questionDiscoveryLimit)] {
		id, answerID := zhihuQuestionPathIDs(item.URL)
		title := strings.TrimSpace(plainText(item.Title))
		if id == "" || answerID != "" || title == "" || seen[id] {
			continue
		}
		seen[id] = true
		questions = append(questions, ZhihuQuestion{ID: id, Title: title, URL: item.URL})
	}
	return questions, nil
}

func (c *Client) ZhihuQuestionAnswers(ctx context.Context, questionID string, offset int64) (ZhihuAnswerPage, error) {
	if !zhihuQuestionID.MatchString(questionID) || offset < 0 || offset > maxZhihuAnswerOffset {
		return ZhihuAnswerPage{}, &Error{"invalid_request", "知乎问题标识或回答分页参数无效。"}
	}
	client, err := c.zhihuSearchClient()
	if err != nil {
		return ZhihuAnswerPage{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, sourceSearchTimeout)
	defer cancel()
	result, err := client.QuestionAnswers(ctx, zhihu.QuestionAnswersOptions{
		QuestionURL: "https://www.zhihu.com/question/" + questionID, Offset: offset, Limit: questionDiscoveryLimit,
	})
	if err != nil {
		return ZhihuAnswerPage{}, searchError(err)
	}
	page := ZhihuAnswerPage{Answers: make([]ZhihuAnswer, 0, questionDiscoveryLimit)}
	if !result.Paging.IsEnd {
		next := *result.Paging.NextOffset // The SDK requires a next offset on unfinished pages.
		if next <= offset || next > maxZhihuAnswerOffset {
			return ZhihuAnswerPage{}, &Error{"zhihu_invalid_response", "知乎返回的回答分页信息无效，请稍后重试。"}
		}
		page.NextOffset = &next
	}
	seen := make(map[string]bool)
	for _, item := range result.Items[:min(len(result.Items), questionDiscoveryLimit)] {
		id, answerID := zhihuQuestionPathIDs(item.URL)
		excerpt := strings.TrimSpace(plainText(item.Summary))
		if id != questionID || answerID == "" || excerpt == "" || seen[answerID] {
			continue
		}
		seen[answerID] = true
		page.Answers = append(page.Answers, ZhihuAnswer{ID: answerID, Excerpt: excerpt, URL: item.URL})
	}
	return page, nil
}

func zhihuQuestionPathIDs(rawURL string) (questionID, answerID string) {
	key := sourceURLKey(rawURL, true)
	if key == "" {
		return "", ""
	}
	parsed, err := url.Parse(key)
	if err != nil {
		return "", ""
	}
	matches := zhihuQuestionPath.FindStringSubmatch(parsed.EscapedPath())
	if matches == nil {
		return "", ""
	}
	return matches[1], matches[2]
}
