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
	"kanshan.local/api/internal/provider"
	"kanshan.local/api/internal/repository"
)

type pathAdjustmentsAPI struct {
	db     *sql.DB
	client *provider.Client
}

func registerPathAdjustments(routes *gin.RouterGroup, db *sql.DB, client *provider.Client) {
	api := pathAdjustmentsAPI{db: db, client: client}
	routes.GET("/goals/:goal_id/path-versions", api.versions)
	routes.POST("/goals/:goal_id/path-adjustments", api.create)
	routes.PUT("/goals/:goal_id/path-adjustments/:adjustment_id/confirm", api.confirm)
}

func pathAdjustmentError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		fail(c, http.StatusNotFound, "not_found", "找不到该学习目标或调整方案。")
	case errors.Is(err, repository.ErrPathChanged):
		fail(c, http.StatusConflict, "path_changed", "学习路径或阶段进度已变化，请刷新后重试。")
	case errors.Is(err, repository.ErrPathAdjustmentUnavailable):
		fail(c, http.StatusConflict, "path_adjustment_unavailable", "当前无法执行这项规划，请检查阶段进度和待细化的里程碑。")
	default:
		storageFailure(c, err)
	}
}

func (api pathAdjustmentsAPI) versions(c *gin.Context) {
	versions, err := repository.ListPathVersions(c.Request.Context(), api.db, c.GetString("user_id"), c.Param("goal_id"))
	if err != nil {
		pathAdjustmentError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"versions": versions})
}

func (api pathAdjustmentsAPI) create(c *gin.Context) {
	var input struct {
		Feedback        string `json:"feedback"`
		ExpectedVersion int    `json:"expected_version"`
		Mode            string `json:"mode"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(&struct{}{}) != io.EOF ||
		(input.Mode != "" && input.Mode != "adjust" && input.Mode != "extend") ||
		(input.Mode != "extend" && strings.TrimSpace(input.Feedback) == "") ||
		utf8.RuneCountInString(input.Feedback) > 800 || input.ExpectedVersion < 1 {
		fail(c, http.StatusBadRequest, "invalid_request", "请检查规划方式、反馈和路径版本。")
		return
	}
	feedback := strings.TrimSpace(input.Feedback)
	ctx, userID := c.Request.Context(), c.GetString("user_id")
	readBasis := repository.ReadPathAdjustmentContext
	if input.Mode == "extend" {
		readBasis = repository.ReadPathExtensionContext
	}
	basis, err := readBasis(ctx, api.db, userID, c.Param("goal_id"), input.ExpectedVersion)
	if err != nil {
		pathAdjustmentError(c, err)
		return
	}
	modelInput := provider.PathAdjustmentInput{GoalTitle: basis.Goal.Title, Feedback: feedback, Steps: make([]provider.PathAdjustmentStage, 0, len(basis.Goal.Steps)), ReviewPoints: []provider.PathReviewPoint{}}
	if basis.Extend {
		milestone := provider.Step(basis.Goal.Milestones[0])
		modelInput.Milestone = &milestone
	}
	for _, stage := range basis.Goal.Steps {
		modelInput.Steps = append(modelInput.Steps, provider.PathAdjustmentStage{ID: stage.ID, Title: stage.Title, Description: stage.Description, Completed: stage.Completed})
	}
	for _, task := range basis.ReviewTasks {
		if task.GoalID == basis.Goal.ID && task.Status != "mastered" {
			modelInput.ReviewPoints = append(modelInput.ReviewPoints, provider.PathReviewPoint{StepID: task.StepID, Focus: task.Focus})
		}
	}
	plan, err := api.client.AdjustPath(ctx, modelInput)
	if err != nil {
		var upstream *provider.Error
		if errors.As(err, &upstream) {
			fail(c, http.StatusServiceUnavailable, upstream.Code, upstream.Message)
		} else {
			fail(c, http.StatusServiceUnavailable, "model_unavailable", "暂时无法生成调整方案，请稍后重试。")
		}
		return
	}
	steps := make([]repository.PathDraftStep, 0, len(plan.Steps))
	for _, stage := range plan.Steps {
		steps = append(steps, repository.PathDraftStep{Title: stage.Title, Description: stage.Description})
	}
	adjustment, err := repository.CreatePathAdjustment(ctx, api.db, userID, basis, feedback, plan.Reason, steps)
	if err != nil {
		pathAdjustmentError(c, err)
		return
	}
	c.JSON(http.StatusCreated, adjustment)
}

func (api pathAdjustmentsAPI) confirm(c *gin.Context) {
	var input any
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10))
	if decoder.Decode(&input) != io.EOF {
		fail(c, http.StatusBadRequest, "invalid_request", "确认调整方案不需要请求内容。")
		return
	}
	version, err := repository.ConfirmPathAdjustment(c.Request.Context(), api.db, c.GetString("user_id"), c.Param("goal_id"), c.Param("adjustment_id"))
	if err != nil {
		pathAdjustmentError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"path_version": version})
}
