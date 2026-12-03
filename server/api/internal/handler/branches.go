package handler

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"kanshan.local/api/internal/repository"
)

func branchError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		fail(c, 404, "not_found", "找不到该学习位置或原问题。")
	case errors.Is(err, repository.ErrBranchConflict):
		fail(c, 409, "idempotency_conflict", "该请求标识已用于另一个分支。")
	default:
		storageFailure(c, err)
	}
}

func (api *learningAPI) createBranch(c *gin.Context) {
	var input struct {
		Question string `json:"question"`
		SourceID string `json:"source_id"`
	}
	key := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10))
	decoder.DisallowUnknownFields()
	if key == "" || utf8.RuneCountInString(key) > 128 || decoder.Decode(&input) != nil || decoder.Decode(&struct{}{}) != io.EOF {
		fail(c, 400, "invalid_request", "请提供问题和有效的请求标识。")
		return
	}
	input.Question, input.SourceID = strings.TrimSpace(input.Question), strings.TrimSpace(input.SourceID)
	if (input.Question == "") == (input.SourceID == "") || utf8.RuneCountInString(input.Question) > 8000 || utf8.RuneCountInString(input.SourceID) > 128 {
		fail(c, 400, "invalid_request", "请输入一个问题，或从已有提问开分支。")
		return
	}
	branch, err := repository.CreateBranch(c.Request.Context(), api.db, c.GetString("user_id"), c.Param("goal_id"), c.Param("step_id"), key, input.Question, input.SourceID)
	if err != nil {
		branchError(c, err)
		return
	}
	c.JSON(http.StatusCreated, branch)
}

func (api *learningAPI) listBranches(c *gin.Context) {
	branches, err := repository.ListBranches(c.Request.Context(), api.db, c.GetString("user_id"), c.Param("goal_id"), c.Param("step_id"))
	if err != nil {
		branchError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"branches": branches})
}

func (api *learningAPI) readBranch(c *gin.Context) {
	branch, err := repository.ReadBranch(c.Request.Context(), api.db, c.GetString("user_id"), c.Param("goal_id"), c.Param("branch_id"))
	if err != nil {
		branchError(c, err)
		return
	}
	c.JSON(http.StatusOK, branch)
}
