package api

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/doutorfinancas/pun-sho/api/request"
	"github.com/doutorfinancas/pun-sho/service"
	"github.com/gin-gonic/gin"

	"github.com/doutorfinancas/pun-sho/str"
)

type urlHandler struct {
	unknownPage string
	service     *service.ShortyService
}

func NewURLHandler(unknownPage string, svc *service.ShortyService) HTTPHandler {
	return &urlHandler{
		unknownPage: unknownPage,
		service:     svc,
	}
}

func (h *urlHandler) Routes(rg *gin.RouterGroup) {
	rg.GET("/:slug", h.RedirectLinkIfExists)
	rg.GET("/:slug/", h.RedirectLinkIfExists)
}

func (h *urlHandler) Group() *string {
	return str.ToStringNil("s")
}

func (h *urlHandler) RedirectLinkIfExists(c *gin.Context) {
	slug := c.Param("slug")
	if slug == "" {
		c.Redirect(http.StatusFound, h.unknownPage)
		return
	}

	meta := c.Request.URL.Query()
	for k, v := range c.Request.Header {
		// by default, if same key is sent, we override with header information since it's harder
		// to mess with it in user land (browser will be on our side)
		meta[k] = v
	}

	req := &request.Redirect{
		UserAgent: c.Request.UserAgent(),
		IP:        ReadUserIP(c.Request),
		Meta:      meta,
		Extra:     fmt.Sprintf("Map: %v", c.Request.URL.Query()),
	}

	sho, err := h.service.CreateVisit(slug, req)
	if err != nil {
		c.Redirect(http.StatusFound, h.unknownPage)
		return
	}

	if !h.service.CanRedirect(sho) {
		c.Redirect(http.StatusFound, h.unknownPage)
		return
	}

	c.Header("Cache-Control", "private, max-age=90")
	c.Redirect(http.StatusFound, mergeQueryParams(sho.Link, c.Request.URL.Query()))
}

// mergeQueryParams forwards the query parameters received on the short link to the destination.
// Parameters already defined on the destination win, so the link owner's values can't be overridden.
func mergeQueryParams(link string, incoming url.Values) string {
	if len(incoming) == 0 {
		return link
	}

	u, err := url.Parse(link)
	if err != nil {
		return link
	}

	existing := destinationKeys(u.RawQuery)

	extra := url.Values{}
	for k, values := range incoming {
		if _, taken := existing[k]; taken {
			continue
		}

		for _, v := range values {
			extra.Add(k, v)
		}
	}

	if len(extra) == 0 {
		return link
	}

	// append to the raw query rather than re-encoding it, so the destination's own
	// parameters keep their exact order and escaping (signed URLs depend on both)
	if u.RawQuery == "" {
		u.RawQuery = extra.Encode()
	} else {
		u.RawQuery += "&" + extra.Encode()
	}

	return u.String()
}

// destinationKeys collects the parameter names already present in a raw query string.
// It doesn't rely on url.ParseQuery because that drops whole fields it can't decode
// (a legacy ";" separator, for instance), which would let a caller override a key the
// link owner had configured. Only the names matter here, so values are never decoded.
func destinationKeys(rawQuery string) map[string]struct{} {
	keys := make(map[string]struct{})

	for rawQuery != "" {
		var field string
		field, rawQuery, _ = strings.Cut(rawQuery, "&")

		// legacy queries may separate fields with ";" instead of "&"
		for field != "" {
			var pair string
			pair, field, _ = strings.Cut(field, ";")

			// an empty field holds no name at all, while "=value" holds one: the empty name,
			// which Go parses as a real key and a caller could otherwise override
			if pair == "" {
				continue
			}

			key, _, _ := strings.Cut(pair, "=")
			if decoded, err := url.QueryUnescape(key); err == nil {
				key = decoded
			}

			keys[key] = struct{}{}
		}
	}

	return keys
}

func ReadUserIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		if i := strings.Index(xff, ","); i != -1 {
			return strings.TrimSpace(xff[:i])
		}
		return strings.TrimSpace(xff)
	}
	if xri := r.Header.Get("X-Real-Ip"); xri != "" {
		return xri
	}
	return r.RemoteAddr
}
