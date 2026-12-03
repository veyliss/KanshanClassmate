package handler

import (
	"net/http"
	"net/url"
	"time"
	// Keep IANA timezone rules available in runtime images without system tzdata.
	_ "time/tzdata"

	"github.com/gin-gonic/gin"
	"kanshan.local/api/internal/repository"
)

func (api *learningAPI) dailySummary(c *gin.Context) {
	query, queryErr := url.ParseQuery(c.Request.URL.RawQuery)
	dateText, zone := query.Get("date"), query.Get("timezone")
	date, err := time.Parse(time.DateOnly, dateText)
	if queryErr != nil || len(query["date"]) != 1 || len(query["timezone"]) != 1 || err != nil || len(dateText) != len(time.DateOnly) ||
		date.Year() < 1 || date.Year() > 9999 || date.Format(time.DateOnly) != dateText || zone == "" || zone == "Local" {
		fail(c, http.StatusBadRequest, "invalid_request", "请提供 YYYY-MM-DD 日期和有效的 IANA 时区。")
		return
	}
	location, err := time.LoadLocation(zone)
	if err != nil {
		fail(c, http.StatusBadRequest, "invalid_request", "请提供 YYYY-MM-DD 日期和有效的 IANA 时区。")
		return
	}
	summary, err := repository.ReadDailySummary(c.Request.Context(), api.db, c.GetString("user_id"), date, location)
	if err != nil {
		storageFailure(c, err)
		return
	}
	c.JSON(http.StatusOK, summary)
}
