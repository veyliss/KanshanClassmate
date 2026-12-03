package handler

import (
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"kanshan.local/api/internal/repository"
)

type companionAPI struct{ db *sql.DB }

func registerCompanion(routes *gin.RouterGroup, db *sql.DB) {
	api := companionAPI{db: db}
	routes.GET("/companion/settings", api.settings)
	routes.PATCH("/companion/settings", api.updateSettings)
	routes.POST("/companion/greeting", api.greeting)
}

func (api companionAPI) settings(c *gin.Context) {
	settings, err := repository.GetCompanionSettings(c.Request.Context(), api.db, c.GetString("user_id"))
	if err != nil {
		storageFailure(c, err)
		return
	}
	c.JSON(http.StatusOK, settings)
}

func (api companionAPI) updateSettings(c *gin.Context) {
	var input map[string]*bool
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10))
	if decoder.Decode(&input) != nil || decoder.Decode(&struct{}{}) != io.EOF || len(input) == 0 {
		fail(c, http.StatusBadRequest, "invalid_request", "请提供至少一项有效的陪伴设置。")
		return
	}
	var patch repository.CompanionSettingsPatch
	for name, value := range input {
		if value == nil {
			fail(c, http.StatusBadRequest, "invalid_request", "陪伴设置只能使用 true 或 false。")
			return
		}
		switch name {
		case "greetings_enabled":
			patch.GreetingsEnabled = value
		case "do_not_disturb":
			patch.DoNotDisturb = value
		case "resting":
			patch.Resting = value
		default:
			fail(c, http.StatusBadRequest, "invalid_request", "请提供有效的陪伴设置字段。")
			return
		}
	}
	settings, err := repository.UpdateCompanionSettings(c.Request.Context(), api.db, c.GetString("user_id"), patch)
	if err != nil {
		storageFailure(c, err)
		return
	}
	c.JSON(http.StatusOK, settings)
}

func (api companionAPI) greeting(c *gin.Context) {
	var input any
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10))
	if decoder.Decode(&input) != io.EOF {
		fail(c, http.StatusBadRequest, "invalid_request", "领取在线问候不需要请求内容。")
		return
	}
	claim, err := repository.ClaimOnlineGreeting(c.Request.Context(), api.db, c.GetString("user_id"), time.Now().UTC())
	if err != nil {
		storageFailure(c, err)
		return
	}
	c.JSON(http.StatusOK, claim)
}
