package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/doutorfinancas/pun-sho/api/response"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/doutorfinancas/pun-sho/api/request"
	"github.com/doutorfinancas/pun-sho/service"
	"github.com/doutorfinancas/pun-sho/str"
)

type shortenerHandler struct {
	shortySvc    *service.ShortyService
	analyticsSvc *service.AnalyticsService
}

func NewShortenerHandler(shortySvc *service.ShortyService, analyticsSvc *service.AnalyticsService) HTTPHandler {
	return &shortenerHandler{
		shortySvc:    shortySvc,
		analyticsSvc: analyticsSvc,
	}
}

func (h *shortenerHandler) Routes(rg *gin.RouterGroup) {
	rg.GET("/:id", h.GetLinkInformation)
	rg.GET("/:id/stats", h.GetLinkStats)
	rg.GET("", h.ListLinks)
	rg.GET("/visits", h.ListVisitCountsSince)
	rg.POST("", h.CreateLink)
	rg.PATCH("/:id", h.EditLink)
	rg.DELETE("/:id", h.RemoveLink)
}

func (h *shortenerHandler) Group() *string {
	return str.ToStringNil("short")
}

// GetLinkInformation godoc
// @Tags Short
// @Summary get your shortlink information
// @Schemes
// @Description retrieves full information for the give shortlink
// @Param token header string false "Authorization token"
// @Param id path string true "ShortLink ID"
// @Param from query string false "accesses from date 'YYYY-mm-dd'"
// @Param until query string false "accesses until date 'YYYY-mm-dd'"
// @Param show_accesses query boolean false "display accesses column"
// @Success 200 {object} entity.Shorty "response"
// @Failure 400 {object} response.FailureResponse "error"
// @Failure 404 {object} response.FailureResponse "not found"
// @Router /short/{id} [get]
func (h *shortenerHandler) GetLinkInformation(c *gin.Context) {
	id := c.Param("id")
	if id == "" {
		c.JSON(
			http.StatusBadRequest,
			response.NewFailure("no id provided"),
		)
	}
	parsed := uuid.MustParse(id)
	from := c.Query("from")
	until := c.Query("until")

	showAccessesStr := c.Query("show_accesses")
	showAccesses := true
	if showAccessesStr != "" {
		var err error
		showAccesses, err = strconv.ParseBool(showAccessesStr)
		if err != nil {
			c.JSON(http.StatusBadRequest, "invalid value for show_accesses")
			return
		}
	}
	shorty, err := h.shortySvc.FindShortyByID(parsed, from, until, showAccesses)
	if err != nil {
		var valErr *service.ValidationError
		if errors.As(err, &valErr) {
			c.JSON(http.StatusBadRequest, response.NewFailure(valErr.Error()))
			return
		}
		c.JSON(http.StatusNotFound, response.NewFailure("shorty not found"))
		return
	}

	c.JSON(http.StatusOK, shorty)
}

// GetLinkStats godoc
// @Tags Short
// @Summary Get visit statistics grouped by period
// @Schemes
// @Description Returns visits for a shortlink grouped by period (day/week/month/year) for the given date range
// @Param token header string false "Authorization token"
// @Param id path string true "ShortLink ID"
// @Param from query string true "start date 'YYYY-MM-DD'"
// @Param until query string true "end date 'YYYY-MM-DD'"
// @Param granularity query string false "grouping: 'auto' or 'day' (default: auto)"
// @Success 200 {object} service.VisitStatsResponse "response"
// @Failure 400 {object} response.FailureResponse "error"
// @Failure 404 {object} response.FailureResponse "not found"
// @Router /short/{id}/stats [get]
func (h *shortenerHandler) GetLinkStats(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, response.NewFailure("invalid id"))
		return
	}

	fromStr := c.Query("from")
	untilStr := c.Query("until")

	if fromStr == "" || untilStr == "" {
		c.JSON(http.StatusBadRequest, response.NewFailure("from and until are required"))
		return
	}

	from, until, err := service.ParseDateRange(fromStr, untilStr)
	if err != nil {
		var valErr *service.ValidationError
		if errors.As(err, &valErr) {
			c.JSON(http.StatusBadRequest, response.NewFailure(valErr.Error()))
			return
		}
		c.JSON(http.StatusBadRequest, response.NewFailure("invalid date parameters"))
		return
	}

	granularity, err := service.ParseGranularity(c.Query("granularity"))
	if err != nil {
		var valErr *service.ValidationError
		if errors.As(err, &valErr) {
			c.JSON(http.StatusBadRequest, response.NewFailure(valErr.Error()))
			return
		}
		c.JSON(http.StatusBadRequest, response.NewFailure("invalid granularity"))
		return
	}

	result := h.analyticsSvc.VisitsByPeriod(id, *from, *until, granularity)
	c.JSON(http.StatusOK, result)
}

// ListLinks godoc
// @Tags Short
// @Summary Lists your shorlinks
// @Schemes
// @Description Lists all the shortlinks available
// @Param token header string false "Authorization token"
// @Param limit query int false "limit"
// @Param offset query int false "offset"
// @Param with_qr query bool false "include qr code"
// @Param labels query string false "filter by labels (comma-separated)"
// @Produce json
// @Success 200 {object} []entity.Shorty "response"
// @Failure 400 {object} response.FailureResponse "error"
// @Router /short [get]
func (h *shortenerHandler) ListLinks(c *gin.Context) {
	limitStr := c.Query("limit")
	offsetStr := c.Query("offset")
	withQRStr := c.Query("with_qr")
	withQR := withQRStr != "false"
	labelsStr := c.Query("labels")

	limit, offset, message, err := validateLimitAndOffset(limitStr, offsetStr)
	if err != nil {
		c.JSON(
			http.StatusBadRequest,
			response.NewFailure(message),
		)
		return
	}

	labels := parseLabelsParam(labelsStr)

	links, err := h.shortySvc.List(c.Request.Context(), withQR, labels, "", nil, nil, limit, offset)
	if err != nil {
		c.JSON(
			http.StatusBadRequest,
			response.NewFailure("kaput, no links for you"),
		)
		return
	}

	c.JSON(http.StatusOK, links)
}

// ListVisitCountsSince godoc
// @Tags Short
// @Summary Visit totals for links visited since a timestamp
// @Schemes
// @Description Returns lifetime visit and redirect totals, only for links with at least one visit at or after `since` (at most 90 days ago). Use it to sync counts incrementally instead of paging the whole list; overlap windows between polls (e.g. last poll minus a margin) because a visit committed just after a poll keeps an earlier created_at.
// @Param token header string false "Authorization token"
// @Param since query string true "RFC3339 timestamp, e.g. 2026-11-02T00:00:00Z"
// @Param labels query string false "comma separated labels; matches links with any of them"
// @Produce json
// @Success 200 {array} entity.ShortyVisitCount "response"
// @Failure 400 {object} response.FailureResponse "error"
// @Failure 500 {object} response.FailureResponse "error"
// @Router /short/visits [get]
func (h *shortenerHandler) ListVisitCountsSince(c *gin.Context) {
	sinceStr := c.Query("since")
	if sinceStr == "" {
		c.JSON(http.StatusBadRequest, response.NewFailure("since is required"))
		return
	}

	since, err := time.Parse(time.RFC3339, sinceStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, response.NewFailure("since must be an RFC3339 timestamp"))
		return
	}

	counts, err := h.shortySvc.VisitCountsSince(c.Request.Context(), parseLabelsParam(c.Query("labels")), since)
	if err != nil {
		var valErr *service.ValidationError
		if errors.As(err, &valErr) {
			c.JSON(http.StatusBadRequest, response.NewFailure(valErr.Error()))
			return
		}
		c.JSON(http.StatusInternalServerError, response.NewFailure("could not load visit counts"))
		return
	}

	c.JSON(http.StatusOK, counts)
}

func parseLabelsParam(labelsStr string) []string {
	if labelsStr == "" {
		return nil
	}

	raw := strings.Split(labelsStr, ",")
	cleaned := make([]string, 0, len(raw))
	for i := range raw {
		l := strings.TrimSpace(raw[i])
		if l != "" {
			cleaned = append(cleaned, l)
		}
	}

	return cleaned
}

// CreateLink godoc
// @Tags Short
// @Summary Creates a shortlink for a given url
// @Schemes
// @Description Creates a shortlink for a given url, optionally setting a ttl and a redirection limit. When the destination policy is enforced, a link that breaks it is refused with "destination not allowed"
// @Param token header string false "Authorization token"
// @Param request body request.CreateShorty true "Request"
// @Produce json
// @Success 201 {object} entity.Shorty "response"
// @Failure 400 {object} response.FailureResponse "error"
// @Router /short [post]
func (h *shortenerHandler) CreateLink(c *gin.Context) {
	m := &request.CreateShorty{}
	err := c.BindJSON(m)
	if err != nil {
		c.JSON(
			http.StatusBadRequest,
			response.NewFailure("invalid payload"),
		)
		return
	}

	s, err := h.shortySvc.Create(m)
	if err != nil {
		c.JSON(
			http.StatusBadRequest,
			response.NewFailure(saveFailureMessage(err)),
		)
		return
	}

	c.JSON(http.StatusCreated, s)
}

func saveFailureMessage(err error) string {
	var valErr *service.ValidationError
	if errors.As(err, &valErr) {
		return valErr.Error()
	}

	return "kaput, no save"
}

// EditLink godoc
// @Tags Short
// @Summary Edits a shortlink
// @Schemes
// @Description Edits a shortlink, allowing to set TTL, cancel the link or change the redirection limit or associated link. When the destination policy is enforced, a link that breaks it is refused with "destination not allowed"
// @Param token header string false "Authorization token"
// @Param id path string true "ShortLink ID"
// @Param request body request.UpdateShorty true "Request"
// @Produce json
// @Success 200 {object} entity.Shorty "response"
// @Failure 400 {object} response.FailureResponse "error"
// @Failure 404 {object} response.FailureResponse "not found"
// @Router /short/{id} [patch]
func (h *shortenerHandler) EditLink(c *gin.Context) {
	id := c.Param("id")
	m := &request.UpdateShorty{}
	err := c.BindJSON(m)
	if err != nil || id == "" {
		c.JSON(
			http.StatusBadRequest,
			response.NewFailure("invalid payload"),
		)
		return
	}

	shorty, err := h.shortySvc.FindShortyByID(uuid.MustParse(id), "", "", true)
	if err != nil {
		c.JSON(http.StatusNotFound, "shorty not found")
		return
	}

	updatedShorty, err := h.shortySvc.Update(m, shorty)
	if err != nil {
		c.JSON(
			http.StatusBadRequest,
			response.NewFailure(saveFailureMessage(err)),
		)
		return
	}

	c.JSON(http.StatusOK, updatedShorty)
}

// RemoveLink godoc
// @Tags Short
// @Summary Deletes a shortlink
// @Schemes
// @Description Deletes a shortlink
// @Param token header string false "Authorization token"
// @Param id path string true "ShortLink ID"
// @Param request body request.UpdateShorty true "Request"
// @Produce json
// @Success 204 string false ""
// @Failure 400 {object} response.FailureResponse "error"
// @Failure 404 {object} response.FailureResponse "not found"
// @Router /short/{id} [delete]
func (h *shortenerHandler) RemoveLink(c *gin.Context) {
	id := c.Param("id")
	if id == "" {
		c.JSON(
			http.StatusBadRequest,
			response.NewFailure("no id provided"),
		)
	}
	parsed := uuid.MustParse(id)
	err := h.shortySvc.DeleteShortyByUUID(parsed)
	if err != nil {
		c.JSON(
			http.StatusBadRequest,
			response.NewFailure("kaput, no delete"),
		)
	}
	c.JSON(http.StatusNoContent, nil)
}
