package handler

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"kanshan.local/api/internal/provider"
	"kanshan.local/api/internal/repository"
)

type questionDiscoveryAPI struct {
	db     *sql.DB
	client *provider.Client
}

func registerQuestionDiscovery(routes *gin.RouterGroup, db *sql.DB, client *provider.Client) {
	api := questionDiscoveryAPI{db: db, client: client}
	const path = "/goals/:goal_id/zhihu-questions"
	routes.GET(path, api.recommendations)
	routes.GET(path+"/:question_id/answers", api.answers)
}

func (api questionDiscoveryAPI) stage(c *gin.Context) (repository.Lesson, bool) {
	stepID := c.Query("step_id")
	if strings.TrimSpace(stepID) == "" {
		fail(c, http.StatusBadRequest, "invalid_request", "请选择一个学习阶段。")
		return repository.Lesson{}, false
	}
	goal, stage, err := repository.ReadStageTitles(c.Request.Context(), api.db, c.GetString("user_id"), c.Param("goal_id"), stepID)
	if errors.Is(err, sql.ErrNoRows) {
		fail(c, http.StatusNotFound, "not_found", "找不到该学习阶段。")
		return repository.Lesson{}, false
	}
	if err != nil {
		storageFailure(c, err)
		return repository.Lesson{}, false
	}
	return repository.Lesson{Goal: goal, Stage: stage}, true
}

func (api questionDiscoveryAPI) recommendations(c *gin.Context) {
	lesson, ok := api.stage(c)
	if !ok {
		return
	}
	topic := joinSearchKeywords(trimSearchKeywords(lesson.Stage, 36), searchKeywords(lesson.Goal))
	items, err := api.client.RecommendZhihuQuestions(c.Request.Context(), topic)
	if err != nil {
		questionDiscoveryError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"questions": items})
}

func (api questionDiscoveryAPI) answers(c *gin.Context) {
	if _, ok := api.stage(c); !ok {
		return
	}
	var offset int64
	if values := c.QueryArray("offset"); len(values) > 0 {
		var err error
		offset, err = strconv.ParseInt(values[0], 10, 64)
		if len(values) != 1 || err != nil {
			fail(c, http.StatusBadRequest, "invalid_request", "回答分页参数无效。")
			return
		}
	}
	page, err := api.client.ZhihuQuestionAnswers(c.Request.Context(), c.Param("question_id"), offset)
	if err != nil {
		questionDiscoveryError(c, err)
		return
	}
	c.JSON(http.StatusOK, page)
}

func questionDiscoveryError(c *gin.Context, err error) {
	var upstream *provider.Error
	if !errors.As(err, &upstream) {
		fail(c, http.StatusServiceUnavailable, "zhihu_unavailable", "暂时无法获取知乎问题或回答，请稍后重试。")
		return
	}
	status := http.StatusServiceUnavailable
	if upstream.Code == "invalid_request" {
		status = http.StatusBadRequest
	}
	fail(c, status, upstream.Code, upstream.Message)
}
