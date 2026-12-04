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

type learningNotesAPI struct{ db *sql.DB }

func registerLearningNotes(routes *gin.RouterGroup, db *sql.DB) {
	api := learningNotesAPI{db: db}
	const path = "/goals/:goal_id/steps/:step_id/note"
	routes.GET(path, api.read)
	routes.PUT(path, api.save)
	routes.POST(path+"/excerpts", api.excerpt)
	routes.DELETE(path+"/excerpts/:excerpt_id", api.removeExcerpt)
	routes.POST(path+"/carry", api.carry)
}

func noteResult(c *gin.Context, data any, err error) {
	switch {
	case err == nil:
		c.JSON(http.StatusOK, data)
	case errors.Is(err, sql.ErrNoRows):
		fail(c, http.StatusNotFound, "not_found", "找不到这个学习节点或原内容。")
	case errors.Is(err, repository.ErrNoteConflict):
		fail(c, http.StatusConflict, "note_conflict", "笔记已在另一个窗口更新，草稿仍可恢复。")
	case errors.Is(err, repository.ErrNoteSelection):
		fail(c, http.StatusBadRequest, "invalid_note_selection", "请重新选择原内容中的片段和对应参考资料。")
	case errors.Is(err, repository.ErrNoteExcerptLimit):
		fail(c, http.StatusConflict, "note_excerpt_limit", "一份笔记最多可保存 100 条摘录。")
	default:
		storageFailure(c, err)
	}
}

func decodeNoteInput(c *gin.Context, input any, limit int64) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, limit))
	decoder.DisallowUnknownFields()
	return decoder.Decode(input) == nil && decoder.Decode(&struct{}{}) == io.EOF
}

func (api learningNotesAPI) read(c *gin.Context) {
	note, err := repository.ReadLearningNote(c.Request.Context(), api.db, c.GetString("user_id"), c.Param("goal_id"), c.Param("step_id"))
	noteResult(c, note, err)
}

func (api learningNotesAPI) save(c *gin.Context) {
	var input struct {
		Content  *string `json:"content"`
		Revision *int64  `json:"revision"`
	}
	if !decodeNoteInput(c, &input, 192<<10) || input.Content == nil || input.Revision == nil || *input.Revision < 0 ||
		strings.ContainsRune(*input.Content, 0) || utf8.RuneCountInString(*input.Content) > 24000 {
		fail(c, http.StatusBadRequest, "invalid_request", "请提供笔记正文及版本。正文上限为 24000 字。")
		return
	}
	note, err := repository.SaveLearningNote(c.Request.Context(), api.db, c.GetString("user_id"), c.Param("goal_id"), c.Param("step_id"),
		repository.NoteEdit{Content: *input.Content, Revision: *input.Revision})
	noteResult(c, note, err)
}

func validNoteSelection(selection repository.NoteSelection) bool {
	text := strings.TrimSpace(selection.Text)
	return text != "" && utf8.RuneCountInString(text) <= 4000 && !strings.ContainsRune(text, 0) && len(selection.CitationNumbers) <= 64
}

func (api learningNotesAPI) excerpt(c *gin.Context) {
	var input struct {
		Kind string `json:"kind"`
		ID   string `json:"id"`
		repository.NoteSelection
	}
	if !decodeNoteInput(c, &input, 32<<10) || (input.Kind != "message" && input.Kind != "card") ||
		strings.TrimSpace(input.ID) == "" || !validNoteSelection(input.NoteSelection) {
		fail(c, http.StatusBadRequest, "invalid_request", "请选择问答或卡片中的片段，单条摘录最多 4000 字。")
		return
	}
	item, err := repository.AddLearningNoteExcerpt(c.Request.Context(), api.db, c.GetString("user_id"), c.Param("goal_id"), c.Param("step_id"),
		input.Kind, input.ID, input.NoteSelection)
	noteResult(c, item, err)
}

func (api learningNotesAPI) removeExcerpt(c *gin.Context) {
	err := repository.DeleteLearningNoteExcerpt(c.Request.Context(), api.db,
		c.GetString("user_id"), c.Param("goal_id"), c.Param("step_id"), c.Param("excerpt_id"))
	if err != nil {
		storageFailure(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (api learningNotesAPI) carry(c *gin.Context) {
	var input struct {
		ExcerptID string `json:"excerpt_id"`
		repository.NoteSelection
	}
	if !decodeNoteInput(c, &input, 32<<10) || !validNoteSelection(input.NoteSelection) {
		fail(c, http.StatusBadRequest, "invalid_request", "请选择要带回主线的片段，单条摘录最多 4000 字。")
		return
	}
	item, err := repository.CarryLearningNoteExcerpt(c.Request.Context(), api.db, c.GetString("user_id"), c.Param("goal_id"), c.Param("step_id"),
		input.ExcerptID, input.NoteSelection)
	noteResult(c, item, err)
}
