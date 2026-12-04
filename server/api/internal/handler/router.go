package handler

import (
	"context"
	"database/sql"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"kanshan.local/api/internal/provider"
)

func NewRouter(db *sql.DB, client *provider.Client) *gin.Engine {
	router := gin.New()
	router.Use(gin.Recovery())
	router.GET("/api/v1/health", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), time.Second)
		defer cancel()
		if err := db.PingContext(ctx); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "unavailable"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})
	routes := registerLearning(router, &learningAPI{db: db, planner: client})
	registerChat(routes, db, client)
	registerQuestionDiscovery(routes, db, client)
	registerHotTopics(routes, client)
	routes.POST("/explore/search", func(c *gin.Context) { exploreSearch(c, client) })
	registerZhida(routes, client)
	registerKnowledgeCards(routes, db)
	registerLearningNotes(routes, db)
	registerStageConclusions(routes, db, client)
	registerReviewTasks(routes, db)
	registerCompanion(routes, db)
	registerPathAdjustments(routes, db, client)
	return router
}
