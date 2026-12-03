package handler

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"kanshan.local/api/internal/repository"
)

type knowledgeCardsAPI struct{ db *sql.DB }

func registerKnowledgeCards(routes *gin.RouterGroup, db *sql.DB) {
	api := knowledgeCardsAPI{db: db}
	routes.GET("/knowledge-cards", api.list)
	routes.POST("/knowledge-cards", api.save)
	routes.GET("/knowledge-cards/:card_id", api.read)
	routes.DELETE("/knowledge-cards/:card_id", api.delete)
}

func knowledgeCardError(c *gin.Context, err error) {
	if errors.Is(err, sql.ErrNoRows) {
		fail(c, http.StatusNotFound, "not_found", "找不到可保存的回答或知识卡片。")
		return
	}
	storageFailure(c, err)
}

func (api knowledgeCardsAPI) list(c *gin.Context) {
	items, err := repository.ListKnowledgeCards(c.Request.Context(), api.db, c.GetString("user_id"), c.Query("goal_id"))
	if err != nil {
		knowledgeCardError(c, err)
		return
	}
	c.JSON(http.StatusOK, items)
}

func (api knowledgeCardsAPI) save(c *gin.Context) {
	var input struct {
		MessageID string `json:"message_id"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(&struct{}{}) != io.EOF || strings.TrimSpace(input.MessageID) == "" {
		fail(c, http.StatusBadRequest, "invalid_request", "请提供要保存的回答标识。")
		return
	}
	card, err := repository.SaveKnowledgeCard(c.Request.Context(), api.db, c.GetString("user_id"), input.MessageID)
	if err != nil {
		knowledgeCardError(c, err)
		return
	}
	c.JSON(http.StatusCreated, card)
}

func (api knowledgeCardsAPI) read(c *gin.Context) {
	card, err := repository.ReadKnowledgeCard(c.Request.Context(), api.db, c.GetString("user_id"), c.Param("card_id"))
	if err != nil {
		knowledgeCardError(c, err)
		return
	}
	c.JSON(http.StatusOK, card)
}

func (api knowledgeCardsAPI) delete(c *gin.Context) {
	err := repository.DeleteKnowledgeCard(c.Request.Context(), api.db, c.GetString("user_id"), c.Param("card_id"))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		storageFailure(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
