package zhihu

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

type SearchOptions struct {
	Query string
	Count int
}

type GlobalSearchOptions struct {
	Query    string
	Count    int
	Filter   string
	SearchDB string
}

type CommentInfo struct {
	Content string `json:"Content"`
}

type SearchItem struct {
	Title           string        `json:"Title"`
	ContentType     string        `json:"ContentType"`
	ContentID       string        `json:"ContentID"`
	ContentText     string        `json:"ContentText"`
	URL             string        `json:"Url"`
	CommentCount    int64         `json:"CommentCount"`
	VoteUpCount     int64         `json:"VoteUpCount"`
	AuthorName      string        `json:"AuthorName"`
	AuthorAvatar    string        `json:"AuthorAvatar"`
	AuthorBadge     string        `json:"AuthorBadge"`
	AuthorBadgeText string        `json:"AuthorBadgeText"`
	EditTime        int64         `json:"EditTime"`
	Comments        []CommentInfo `json:"CommentInfoList,omitempty"`
	AuthorityLevel  string        `json:"AuthorityLevel"`
	RankingScore    float64       `json:"RankingScore,omitempty"`
}

type SearchResults struct {
	HasMore      bool         `json:"HasMore"`
	SearchHashID string       `json:"SearchHashId,omitempty"`
	Items        []SearchItem `json:"Items"`
	EmptyReason  string       `json:"EmptyReason,omitempty"`
}

func (c *Client) SearchZhihu(ctx context.Context, options SearchOptions) (*SearchResults, error) {
	if strings.TrimSpace(options.Query) == "" {
		return nil, &Error{Code: "invalid_request", Message: "知乎搜索关键词不能为空。"}
	}
	count := options.Count
	if count <= 0 {
		count = 10
	}
	if count > 10 {
		count = 10
	}
	query := url.Values{"Query": {options.Query}, "Count": {strconv.Itoa(count)}}
	var result SearchResults
	if err := c.envelope(ctx, http.MethodGet, "/api/v1/content/zhihu_search", query, nil, &result); err != nil {
		return nil, err
	}
	if result.Items == nil {
		return nil, &Error{Code: "invalid_response", Message: "知乎搜索响应缺少结果列表。"}
	}
	return &result, nil
}

func (c *Client) SearchGlobal(ctx context.Context, options GlobalSearchOptions) (*SearchResults, error) {
	if strings.TrimSpace(options.Query) == "" {
		return nil, &Error{Code: "invalid_request", Message: "全网搜索关键词不能为空。"}
	}
	count := options.Count
	if count == 0 {
		count = 10
	}
	if count < 1 || count > 20 {
		return nil, &Error{Code: "invalid_request", Message: "全网搜索数量应为 1～20。"}
	}
	index := options.SearchDB
	if index == "" {
		index = "all"
	}
	if index != "all" && index != "realtime" && index != "static" {
		return nil, &Error{Code: "invalid_request", Message: "全网搜索索引库应为 all、realtime 或 static。"}
	}
	query := url.Values{"Query": {options.Query}, "Count": {strconv.Itoa(count)}, "SearchDB": {index}}
	if options.Filter != "" {
		query.Set("Filter", options.Filter)
	}
	var result SearchResults
	if err := c.envelope(ctx, http.MethodGet, "/api/v1/content/global_search", query, nil, &result); err != nil {
		return nil, err
	}
	if result.Items == nil {
		return nil, &Error{Code: "invalid_response", Message: "全网搜索响应缺少结果列表。"}
	}
	return &result, nil
}

type HotItem struct {
	Title        string `json:"Title"`
	URL          string `json:"Url"`
	ThumbnailURL string `json:"ThumbnailUrl"`
	Summary      string `json:"Summary"`
}

type HotResults struct {
	Total int64     `json:"Total"`
	Items []HotItem `json:"Items"`
}

func (c *Client) HotTopics(ctx context.Context, limit int) (*HotResults, error) {
	if limit <= 0 || limit > 30 {
		limit = 30
	}
	var result HotResults
	query := url.Values{"Limit": {strconv.Itoa(limit)}}
	if err := c.envelope(ctx, http.MethodGet, "/api/v1/content/hot_list", query, nil, &result); err != nil {
		return nil, err
	}
	if result.Items == nil {
		return nil, &Error{Code: "invalid_response", Message: "知乎热榜响应缺少结果列表。"}
	}
	return &result, nil
}

type RecommendationOptions struct {
	// A nil query selects the authenticated account's recommendations.
	Query *string
	Count int
}

type RecommendedQuestion struct {
	Title string `json:"Title"`
	URL   string `json:"Url"`
}

type QuestionRecommendations struct {
	Items []RecommendedQuestion `json:"Items"`
}

func (c *Client) RecommendQuestions(ctx context.Context, options RecommendationOptions) (*QuestionRecommendations, error) {
	count := options.Count
	if count == 0 {
		count = 5
	}
	if count < 1 || count > 20 {
		return nil, &Error{Code: "invalid_request", Message: "推荐问题数量应为 1～20。"}
	}
	query := url.Values{"Count": {strconv.Itoa(count)}}
	if options.Query != nil {
		if strings.TrimSpace(*options.Query) == "" {
			return nil, &Error{Code: "invalid_request", Message: "主题推荐的关键词不能为空。"}
		}
		query.Set("Query", *options.Query)
	}
	var result QuestionRecommendations
	if err := c.envelope(ctx, http.MethodGet, "/api/v1/user/question_recommendations", query, nil, &result); err != nil {
		return nil, err
	}
	if result.Items == nil {
		return nil, &Error{Code: "invalid_response", Message: "问题推荐响应缺少结果列表。"}
	}
	return &result, nil
}

type QuestionAnswersOptions struct {
	QuestionURL string
	Offset      int64
	Limit       int
}

type AnswerSummary struct {
	ContentType  string `json:"ContentType"`
	ContentToken string `json:"ContentToken"`
	URL          string `json:"Url"`
	Summary      string `json:"Summary"`
}

type AnswerPaging struct {
	IsEnd      bool   `json:"IsEnd"`
	NextOffset *int64 `json:"NextOffset,omitempty"`
	Totals     *int64 `json:"Totals,omitempty"`
}

type QuestionAnswerResults struct {
	Items  []AnswerSummary `json:"Items"`
	Paging AnswerPaging    `json:"Paging"`
}

func (c *Client) QuestionAnswers(ctx context.Context, options QuestionAnswersOptions) (*QuestionAnswerResults, error) {
	question, err := url.Parse(options.QuestionURL)
	if err != nil || question == nil {
		return nil, &Error{Code: "invalid_request", Message: "请提供完整的知乎问题链接。"}
	}
	host := strings.ToLower(question.Hostname())
	if (question.Scheme != "https" && question.Scheme != "http") || question.User != nil ||
		(host != "zhihu.com" && !strings.HasSuffix(host, ".zhihu.com")) || !strings.HasPrefix(question.Path, "/question/") {
		return nil, &Error{Code: "invalid_request", Message: "请提供完整的知乎问题链接。"}
	}
	limit := options.Limit
	if limit == 0 {
		limit = 20
	}
	if options.Offset < 0 || limit < 1 || limit > 50 {
		return nil, &Error{Code: "invalid_request", Message: "回答偏移量应为非负数，数量应为 1～50。"}
	}
	query := url.Values{"QuestionUrl": {options.QuestionURL}, "Offset": {strconv.FormatInt(options.Offset, 10)}, "Limit": {strconv.Itoa(limit)}}
	var result QuestionAnswerResults
	if err := c.envelope(ctx, http.MethodGet, "/api/v1/content/question_answers", query, nil, &result); err != nil {
		return nil, err
	}
	if result.Items == nil {
		return nil, &Error{Code: "invalid_response", Message: "问题回答响应缺少摘要列表。"}
	}
	if !result.Paging.IsEnd && result.Paging.NextOffset == nil {
		return nil, &Error{Code: "invalid_response", Message: "问题回答响应缺少下一页偏移量。"}
	}
	return &result, nil
}

type QuotaItem struct {
	APIID          string `json:"APIID"`
	APIName        string `json:"APIName"`
	TotalQuota     int64  `json:"TotalQuota"`
	TotalUsed      int64  `json:"TotalUsed"`
	RemainingQuota int64  `json:"RemainingQuota"`
}

func (c *Client) Quota(ctx context.Context, apiIDs []string) ([]QuotaItem, error) {
	valid := map[string]bool{
		"global_search": true, "zhihu_search": true, "hot_list": true,
		"question_discovery": true, "zhida_openai": true, "tools": true,
		"knowledge": true, "user_data": true, "creator": true,
	}
	for _, id := range apiIDs {
		if !valid[id] {
			return nil, &Error{Code: "invalid_request", Message: "额度能力组标识无效。"}
		}
	}
	query := url.Values{}
	if len(apiIDs) > 0 {
		query.Set("APIIDs", strings.Join(apiIDs, ","))
	}
	var result []QuotaItem
	if err := c.envelope(ctx, http.MethodGet, "/api/v1/quota", query, nil, &result); err != nil {
		return nil, err
	}
	if result == nil {
		return nil, &Error{Code: "invalid_response", Message: "额度查询响应缺少能力组列表。"}
	}
	return result, nil
}
