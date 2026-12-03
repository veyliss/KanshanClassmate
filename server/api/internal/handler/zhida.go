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

func registerZhida(routes *gin.RouterGroup, client *provider.Client) {
	routes.POST("/explore/zhida", func(c *gin.Context) {
		zhidaReply(c, client)
	})
}

func zhidaReply(c *gin.Context, client *provider.Client) {
	var input struct {
		Question string `json:"question"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10))
	decoder.DisallowUnknownFields()
	err := decoder.Decode(&input)
	question := strings.TrimSpace(input.Question)
	if err != nil || question == "" || utf8.RuneCountInString(question) > 2000 || decoder.Decode(&struct{}{}) != io.EOF {
		fail(c, http.StatusBadRequest, "invalid_request", "请输入 1～2000 个字符的直答问题。")
		return
	}
	c.Header("Content-Type", "text/event-stream; charset=utf-8")
	c.Header("Cache-Control", "no-store")
	c.Header("X-Accel-Buffering", "no")
	ctx := c.Request.Context()
	err = client.StreamZhida(ctx, question, func(text string) error {
		return sendEvent(c, "delta", gin.H{"text": text})
	})
	if ctx.Err() != nil {
		return
	}
	if err == nil {
		_ = sendEvent(c, "done", gin.H{"provider": "zhihu_zhida"})
		return
	}
	var problem *provider.Error
	code, message := "zhida_unavailable", "知乎直答未能完成，请重试。"
	if errors.As(err, &problem) {
		code, message = problem.Code, problem.Message
	}
	_ = sendEvent(c, "error", gin.H{"code": code, "message": message})
}
