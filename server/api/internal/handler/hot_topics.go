package handler

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"kanshan.local/api/internal/provider"
)

const hotTopicsTTL = 5 * time.Minute

type hotTopicsAPI struct {
	client  *provider.Client
	gate    chan struct{}
	topics  []provider.HotTopic
	expires time.Time
}

func registerHotTopics(routes *gin.RouterGroup, client *provider.Client) {
	api := &hotTopicsAPI{client: client, gate: make(chan struct{}, 1)}
	routes.GET("/explore/hot-topics", api.list)
}

func (api *hotTopicsAPI) list(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()
	topics, err := api.load(ctx)
	if err != nil {
		var upstream *provider.Error
		if errors.As(err, &upstream) {
			fail(c, http.StatusServiceUnavailable, upstream.Code, upstream.Message)
			return
		}
		fail(c, http.StatusServiceUnavailable, "zhihu_unavailable", "知乎热榜暂时不可用，请稍后重试。")
		return
	}
	c.JSON(http.StatusOK, gin.H{"topics": topics})
}

func (api *hotTopicsAPI) load(ctx context.Context) ([]provider.HotTopic, error) {
	// A refresh and its cache update share a gate. Waiting requests can still cancel.
	select {
	case api.gate <- struct{}{}:
		defer func() { <-api.gate }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if time.Now().Before(api.expires) {
		return api.topics, nil
	}
	topics, err := api.client.HotTopics(ctx)
	if err != nil {
		return nil, err
	}
	api.topics = topics
	api.expires = time.Now().Add(hotTopicsTTL)
	return topics, nil
}
