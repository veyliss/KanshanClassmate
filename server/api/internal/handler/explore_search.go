package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"kanshan.local/api/internal/provider"
)

func exploreSearch(c *gin.Context, client *provider.Client) {
	var input struct {
		Query string `json:"query"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 8<<10))
	decoder.DisallowUnknownFields()
	err := decoder.Decode(&input)
	query := strings.TrimSpace(input.Query)
	if err != nil || query == "" || utf8.RuneCountInString(query) > 200 || decoder.Decode(&struct{}{}) != io.EOF {
		fail(c, http.StatusBadRequest, "invalid_request", "请输入 1～200 个字符的搜索关键词。")
		return
	}
	ctx := c.Request.Context()
	sources, err := client.Search(ctx, query)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		var upstream *provider.Error
		if errors.As(err, &upstream) {
			fail(c, http.StatusServiceUnavailable, upstream.Code, upstream.Message)
			return
		}
		fail(c, http.StatusServiceUnavailable, "zhihu_unavailable", "知乎搜索暂时不可用，请稍后重试。")
		return
	}
	c.JSON(http.StatusOK, gin.H{"sources": sources[:min(10, len(sources))]})
}
