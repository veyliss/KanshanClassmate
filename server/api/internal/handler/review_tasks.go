package handler

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"kanshan.local/api/internal/repository"
)

type reviewTasksAPI struct{ db *sql.DB }

func registerReviewTasks(routes *gin.RouterGroup, db *sql.DB) {
	api := reviewTasksAPI{db: db}
	routes.GET("/review-tasks", api.list)
	routes.GET("/review-tasks/:review_id", api.read)
	routes.PUT("/review-tasks/:review_id/result", api.result)
}

func reviewTaskError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		fail(c, http.StatusNotFound, "not_found", "找不到该复习任务。")
	case errors.Is(err, repository.ErrReviewConflict):
		fail(c, http.StatusConflict, "review_conflict", "复习任务已更新，请刷新后重试。")
	default:
		storageFailure(c, err)
	}
}

func (api reviewTasksAPI) list(c *gin.Context) {
	items, err := repository.ListReviewTasks(c.Request.Context(), api.db, c.GetString("user_id"))
	if err != nil {
		reviewTaskError(c, err)
		return
	}
	c.JSON(http.StatusOK, items)
}

func (api reviewTasksAPI) read(c *gin.Context) {
	item, err := repository.ReadReviewTask(c.Request.Context(), api.db, c.GetString("user_id"), c.Param("review_id"))
	if err != nil {
		reviewTaskError(c, err)
		return
	}
	c.JSON(http.StatusOK, item)
}

func (api reviewTasksAPI) result(c *gin.Context) {
	var input struct {
		Status   string `json:"status"`
		Revision int    `json:"revision"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(&struct{}{}) != io.EOF || input.Revision < 1 ||
		(input.Status != "needs_practice" && input.Status != "mastered") {
		fail(c, http.StatusBadRequest, "invalid_request", "请提供有效的复习结果和任务版本。")
		return
	}
	item, err := repository.SetReviewResult(c.Request.Context(), api.db, c.GetString("user_id"), c.Param("review_id"), input.Status, input.Revision)
	if err != nil {
		reviewTaskError(c, err)
		return
	}
	c.JSON(http.StatusOK, item)
}
