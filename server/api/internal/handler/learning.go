package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"kanshan.local/api/internal/provider"
	"kanshan.local/api/internal/repository"
)

const sessionName = "kanshan_session"

type goalPlanner interface {
	Plan(context.Context, string) (provider.GoalPlan, error)
}

type learningAPI struct {
	db      *sql.DB
	planner goalPlanner
	pending sync.Map
}

func fail(c *gin.Context, status int, code, message string) {
	c.AbortWithStatusJSON(status, gin.H{"code": code, "message": message})
}

func storageFailure(c *gin.Context, err error) {
	_ = c.Error(err)
	fail(c, http.StatusInternalServerError, "storage_error", "暂时无法读取或保存学习记录，请稍后重试。")
}

func (api *learningAPI) user(c *gin.Context) (string, error) {
	token, err := c.Cookie(sessionName)
	if errors.Is(err, http.ErrNoCookie) || token == "" {
		return "", sql.ErrNoRows
	}
	if err != nil {
		return "", err
	}
	return repository.SessionUser(c.Request.Context(), api.db, token)
}

func (api *learningAPI) ensureSession(c *gin.Context) {
	id, err := api.user(c)
	if errors.Is(err, sql.ErrNoRows) {
		var token string
		id, token, err = repository.CreateSession(c.Request.Context(), api.db)
		if err == nil {
			http.SetCookie(c.Writer, &http.Cookie{
				Name: sessionName, Value: token, Path: "/api/v1",
				MaxAge: 30 * 24 * 60 * 60, HttpOnly: true, SameSite: http.SameSiteLaxMode,
				Secure: c.Request.TLS != nil || strings.EqualFold(os.Getenv("COOKIE_SECURE"), "true"),
			})
		}
	}
	if err != nil {
		storageFailure(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"user_id": id})
}

func (api *learningAPI) authenticate(c *gin.Context) {
	id, err := api.user(c)
	if errors.Is(err, sql.ErrNoRows) {
		fail(c, http.StatusUnauthorized, "unauthorized", "学习会话已过期，请重新连接。")
		return
	}
	if err != nil {
		storageFailure(c, err)
		return
	}
	c.Set("user_id", id)
	c.Next()
}

func (api *learningAPI) createGoal(c *gin.Context) {
	var request struct {
		Title string `json:"title"`
	}
	key := c.GetHeader("Idempotency-Key")
	dec := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10))
	if strings.TrimSpace(key) == "" || utf8.RuneCountInString(key) > 128 || dec.Decode(&request) != nil || dec.Decode(&struct{}{}) != io.EOF {
		fail(c, 400, "invalid_request", "请填写学习目标并使用有效的请求标识。")
		return
	}
	title := strings.TrimSpace(request.Title)
	if title == "" || utf8.RuneCountInString(request.Title) > 500 {
		fail(c, 400, "invalid_request", "学习目标应为 1～500 个字符。")
		return
	}
	ctx := c.Request.Context()
	userID := c.GetString("user_id")
	slot := [2]string{userID, key}
	inProgress, loaded := api.pending.LoadOrStore(slot, title)
	if loaded {
		if inProgress != title {
			fail(c, 409, "idempotency_conflict", "该请求标识已经用于其他学习目标。")
		} else {
			fail(c, 409, "in_progress", "正在生成这条学习路径，请稍后重试。")
		}
		return
	}
	defer api.pending.Delete(slot)
	goal, err := repository.GoalByRequest(ctx, api.db, userID, key, title)
	if goal == nil && err == nil {
		var plan provider.GoalPlan
		plan, err = api.planner.Plan(ctx, title)
		if err != nil {
			var upstream *provider.Error
			if errors.As(err, &upstream) {
				fail(c, http.StatusServiceUnavailable, upstream.Code, upstream.Message)
			} else {
				fail(c, http.StatusServiceUnavailable, "planner_unavailable", "暂时无法生成学习路径，请稍后重试。")
			}
			return
		}
		steps := make([]repository.Step, 0, len(plan.Steps))
		for _, stage := range plan.Steps {
			steps = append(steps, repository.Step{Title: stage.Title, Description: stage.Description})
		}
		milestones := make([]repository.PathDraftStep, 0, len(plan.Milestones))
		for _, milestone := range plan.Milestones {
			milestones = append(milestones, repository.PathDraftStep(milestone))
		}
		goal, err = repository.CreateGoal(ctx, api.db, userID, key, title, steps, milestones...)
	}
	if errors.Is(err, repository.ErrKeyConflict) {
		fail(c, 409, "idempotency_conflict", "该请求标识已经用于其他学习目标。")
		return
	}
	if err != nil {
		storageFailure(c, err)
		return
	}
	c.JSON(http.StatusCreated, goal)
}

func (api *learningAPI) home(c *gin.Context) {
	home, err := repository.ReadHome(c.Request.Context(), api.db, c.GetString("user_id"))
	if err != nil {
		storageFailure(c, err)
		return
	}
	c.JSON(http.StatusOK, home)
}

func (api *learningAPI) completion(c *gin.Context) {
	item, err := repository.CompleteStep(c.Request.Context(), api.db, c.GetString("user_id"), c.Param("goal_id"), c.Param("step_id"))
	if errors.Is(err, repository.ErrPathChanged) {
		fail(c, http.StatusConflict, "path_changed", "学习路径已更新，请刷新后选择当前阶段。")
		return
	}
	if errors.Is(err, sql.ErrNoRows) {
		fail(c, 404, "not_found", "找不到该学习阶段。")
		return
	}
	if err != nil {
		storageFailure(c, err)
		return
	}
	c.JSON(http.StatusOK, item)
}

func (api *learningAPI) memories(c *gin.Context) {
	items, err := repository.ListMemories(c.Request.Context(), api.db, c.GetString("user_id"))
	if err != nil {
		storageFailure(c, err)
		return
	}
	c.JSON(http.StatusOK, items)
}

func (api *learningAPI) deleteMemory(c *gin.Context) {
	if err := repository.DeleteMemory(c.Request.Context(), api.db, c.GetString("user_id"), c.Param("memory_id")); err != nil {
		storageFailure(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func registerLearning(router *gin.Engine, api *learningAPI) *gin.RouterGroup {
	group := router.Group("/api/v1", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
	})
	group.POST("/session", api.ensureSession)
	auth := group.Group("", api.authenticate)
	auth.GET("/home", api.home)
	auth.GET("/learning-summary", api.dailySummary)
	auth.POST("/goals", api.createGoal)
	auth.PUT("/goals/:goal_id/steps/:step_id/completion", api.completion)
	auth.GET("/goals/:goal_id/steps/:step_id/branches", api.listBranches)
	auth.POST("/goals/:goal_id/steps/:step_id/branches", api.createBranch)
	auth.GET("/goals/:goal_id/branches/:branch_id", api.readBranch)
	auth.GET("/memories", api.memories)
	auth.DELETE("/memories/:memory_id", api.deleteMemory)
	return auth
}
