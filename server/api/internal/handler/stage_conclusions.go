package handler

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"kanshan.local/api/internal/provider"
	"kanshan.local/api/internal/repository"
)

type stageConclusionsAPI struct {
	db     *sql.DB
	client *provider.Client
}

func registerStageConclusions(routes *gin.RouterGroup, db *sql.DB, client *provider.Client) {
	api := stageConclusionsAPI{db, client}
	const path = "/goals/:goal_id/steps/:step_id/note/conclusions"
	routes.GET(path+"/latest", api.latest)
	routes.POST(path+"/draft", api.draft)
	routes.POST(path, api.save)
}

func (api stageConclusionsAPI) latest(c *gin.Context) {
	result, err := repository.LatestStageConclusion(c.Request.Context(), api.db, c.GetString("user_id"), c.Param("goal_id"), c.Param("step_id"))
	noteResult(c, result, err)
}

func (api stageConclusionsAPI) draft(c *gin.Context) {
	ctx := c.Request.Context()
	material, sources, err := repository.ConclusionMaterial(ctx, api.db, c.GetString("user_id"), c.Param("goal_id"), c.Param("step_id"))
	if errors.Is(err, repository.ErrConclusionMaterial) {
		fail(c, http.StatusConflict, "conclusion_material_missing", "先在分支里问一个问题或记录笔记，再整理结论。")
		return
	}
	if err != nil {
		noteResult(c, nil, err)
		return
	}
	draft, err := api.client.DraftConclusion(ctx, material)
	if err != nil {
		var upstream *provider.Error
		if errors.As(err, &upstream) {
			fail(c, http.StatusServiceUnavailable, upstream.Code, upstream.Message)
		} else {
			fail(c, http.StatusServiceUnavailable, "model_unavailable", "看山暂时无法整理结论，请重试。")
		}
		return
	}
	selected := make([]provider.Source, 0, len(draft.CitationNumbers))
	for _, number := range draft.CitationNumbers {
		selected = append(selected, sources[number-1])
	}
	c.JSON(http.StatusOK, struct {
		provider.ConclusionDetails
		Text    string            `json:"text"`
		Sources []provider.Source `json:"sources"`
	}{draft.ConclusionDetails, draft.Text, selected})
}

func (api stageConclusionsAPI) save(c *gin.Context) {
	var input struct {
		provider.ConclusionDetails
		Text      string   `json:"text"`
		SourceIDs []string `json:"source_ids"`
	}
	if !decodeNoteInput(c, &input, 16<<10) || !provider.ValidConclusion(input.Text, input.ConclusionDetails) ||
		len(input.SourceIDs) > provider.ConclusionSourceLimit {
		fail(c, http.StatusBadRequest, "invalid_request", "请确认结论状态、结论和下一步，参考资料最多 8 条。")
		return
	}
	input.Text, input.NextStep = strings.TrimSpace(input.Text), strings.TrimSpace(input.NextStep)
	item, err := repository.SaveStageConclusion(c.Request.Context(), api.db, c.GetString("user_id"), c.Param("goal_id"), c.Param("step_id"),
		input.Text, input.ConclusionDetails, input.SourceIDs)
	noteResult(c, item, err)
}
