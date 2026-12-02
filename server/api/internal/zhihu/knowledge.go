package zhihu

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

type KnowledgeBase struct {
	KnowledgeBaseID string `json:"KnowledgeBaseID"`
	Name            string `json:"Name"`
	Description     string `json:"Description,omitempty"`
	Relation        string `json:"Relation"`
	IsDefault       bool   `json:"IsDefault"`
	Visibility      string `json:"Visibility"`
	ContentCount    int64  `json:"ContentCount"`
	UpdatedAt       int64  `json:"UpdatedAt"`
}

type KnowledgeBaseResults struct {
	Items []KnowledgeBase `json:"Items"`
}

func (c *Client) KnowledgeBases(ctx context.Context, scope string) (*KnowledgeBaseResults, error) {
	if scope == "" {
		scope = "all"
	}
	if scope != "all" && scope != "created" && scope != "subscribed" {
		return nil, &Error{Code: "invalid_request", Message: "知识库范围应为 all、created 或 subscribed。"}
	}
	var result KnowledgeBaseResults
	if err := c.envelope(ctx, http.MethodGet, "/api/v1/knowledge/bases", url.Values{"Scope": {scope}}, nil, &result); err != nil {
		return nil, err
	}
	if result.Items == nil {
		return nil, &Error{Code: "invalid_response", Message: "知识库响应缺少列表。"}
	}
	return &result, nil
}

type KnowledgeItem struct {
	RecallContentID string `json:"RecallContentID"`
	ContentType     string `json:"ContentType"`
	Title           string `json:"Title"`
	Abstract        string `json:"Abstract,omitempty"`
	CreatedAt       *int64 `json:"CreatedAt,omitempty"`
	UpdatedAt       *int64 `json:"UpdatedAt,omitempty"`
	OriginURL       string `json:"OriginUrl,omitempty"`
}

type KnowledgeItemResults struct {
	Items      []KnowledgeItem `json:"Items"`
	Total      int64           `json:"Total"`
	HasMore    bool            `json:"HasMore"`
	NextCursor string          `json:"NextCursor,omitempty"`
}

func (c *Client) KnowledgeItems(ctx context.Context, baseID, cursor string, limit int) (*KnowledgeItemResults, error) {
	if !knowledgeID(baseID) {
		return nil, &Error{Code: "invalid_request", Message: "知识库 ID 应为十进制数字字符串。"}
	}
	if limit == 0 {
		limit = 20
	}
	if limit < 1 || limit > 20 {
		return nil, &Error{Code: "invalid_request", Message: "知识库内容数量应为 1～20。"}
	}
	query := url.Values{"Limit": {strconv.Itoa(limit)}}
	if cursor != "" {
		query.Set("Cursor", cursor)
	}
	var result KnowledgeItemResults
	if err := c.envelope(ctx, http.MethodGet, "/api/v1/knowledge/bases/"+baseID+"/items", query, nil, &result); err != nil {
		return nil, err
	}
	if result.Items == nil || (result.HasMore && result.NextCursor == "") {
		return nil, &Error{Code: "invalid_response", Message: "知识库内容响应缺少列表或下一页游标。"}
	}
	return &result, nil
}

type KnowledgeSearchOptions struct {
	Query            string   `json:"Query"`
	KnowledgeBaseIDs []string `json:"KnowledgeBaseIDs,omitempty"`
	RecallScopes     []string `json:"RecallScopes,omitempty"`
	Limit            int      `json:"Limit,omitempty"`
}

type KnowledgeMatch struct {
	Content         []string `json:"Content"`
	KnowledgeBaseID string   `json:"KnowledgeBaseID"`
	DocName         string   `json:"DocName"`
	RecallContentID string   `json:"RecallContentID,omitempty"`
	OriginURL       string   `json:"OriginUrl,omitempty"`
}

type KnowledgeSearchResults struct {
	Items []KnowledgeMatch `json:"Items"`
}

func (c *Client) SearchKnowledge(ctx context.Context, options KnowledgeSearchOptions) (*KnowledgeSearchResults, error) {
	if strings.TrimSpace(options.Query) == "" || (len(options.KnowledgeBaseIDs) == 0 && len(options.RecallScopes) == 0) {
		return nil, &Error{Code: "invalid_request", Message: "请填写检索问题并指定知识库或召回范围。"}
	}
	for _, id := range options.KnowledgeBaseIDs {
		if !knowledgeID(id) {
			return nil, &Error{Code: "invalid_request", Message: "知识库 ID 应为十进制数字字符串。"}
		}
	}
	for _, scope := range options.RecallScopes {
		if scope != "personal" && scope != "subscription" && scope != "public" {
			return nil, &Error{Code: "invalid_request", Message: "知识召回范围应为 personal、subscription 或 public。"}
		}
	}
	if options.Limit == 0 {
		options.Limit = 10
	}
	if options.Limit < 1 || options.Limit > 10 {
		return nil, &Error{Code: "invalid_request", Message: "知识检索数量应为 1～10。"}
	}
	var result KnowledgeSearchResults
	if err := c.envelope(ctx, http.MethodPost, "/api/v1/knowledge/search", nil, options, &result); err != nil {
		return nil, err
	}
	if result.Items == nil {
		return nil, &Error{Code: "invalid_response", Message: "知识检索响应缺少结果列表。"}
	}
	return &result, nil
}

func knowledgeID(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
