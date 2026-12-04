package handler

import (
	"github.com/gin-gonic/gin"

	"kanshan.local/api/internal/repository"
)

func (api chatAPI) readLearningResult(c *gin.Context) {
	result, err := repository.ReadLearningResultDraft(c.Request.Context(), api.db,
		c.GetString("user_id"), c.Param("conversation_id"), c.Param("message_id"))
	if err != nil {
		chatError(c, err)
		return
	}
	c.JSON(200, result)
}

func (api chatAPI) saveLearningResult(c *gin.Context) {
	var input struct {
		Status   string `json:"status"`
		Revision *int   `json:"revision"`
	}
	if !decodeNoteInput(c, &input, 4096) || input.Revision == nil || *input.Revision < 0 ||
		(input.Status != "resolved" && input.Status != "needs_practice") {
		fail(c, 400, "invalid_request", "请选择已解决或还需练习，并提供当前结果版本。")
		return
	}
	result, err := repository.SaveLearningResult(c.Request.Context(), api.db,
		c.GetString("user_id"), c.Param("conversation_id"), c.Param("message_id"), input.Status, *input.Revision)
	if err != nil {
		chatError(c, err)
		return
	}
	c.JSON(200, result)
}
