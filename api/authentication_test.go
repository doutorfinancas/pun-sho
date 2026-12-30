package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

func TestAuthenticationMiddleware_Authenticated(t *testing.T) {
	gin.SetMode(gin.TestMode)

	const current, next = "current-token", "next-token"
	header := func(v string) *string { return &v }

	tests := []struct {
		name       string
		token      string
		nextToken  string
		header     *string
		wantStatus int
		wantLogged bool
	}{
		{name: "right token", token: current, header: header(current), wantStatus: http.StatusOK},
		{name: "wrong token", token: current, header: header("nope"), wantStatus: http.StatusUnauthorized},
		{name: "prefix of the token", token: current, header: header("current"), wantStatus: http.StatusUnauthorized},
		{name: "missing token", token: current, wantStatus: http.StatusUnauthorized},
		{name: "empty token", token: current, header: header(""), wantStatus: http.StatusUnauthorized},
		{name: "next token when not configured", token: current, header: header(next), wantStatus: http.StatusUnauthorized},
		{name: "both configured, current used", token: current, nextToken: next, header: header(current), wantStatus: http.StatusOK, wantLogged: true},
		{name: "both configured, next used", token: current, nextToken: next, header: header(next), wantStatus: http.StatusOK},
		{name: "both configured, wrong token", token: current, nextToken: next, header: header("nope"), wantStatus: http.StatusUnauthorized},
		{name: "both configured, missing token", token: current, nextToken: next, wantStatus: http.StatusUnauthorized},
		{name: "same value in both", token: current, nextToken: current, header: header(current), wantStatus: http.StatusOK},
		{name: "only next configured", nextToken: next, header: header(next), wantStatus: http.StatusOK},
		{name: "only next configured, missing token", nextToken: next, wantStatus: http.StatusUnauthorized},
		{name: "none configured, missing token", wantStatus: http.StatusUnauthorized},
		{name: "none configured, empty token", header: header(""), wantStatus: http.StatusUnauthorized},
		{name: "none configured, any token", header: header(current), wantStatus: http.StatusUnauthorized},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			core, logs := observer.New(zapcore.DebugLevel)
			auth := NewAuthenticationMiddleware(zap.New(core), tt.token, tt.nextToken)
			assert.Equal(t, tt.token == "" && tt.nextToken == "", logs.Len() == 1, "startup warning")
			logs.TakeAll()

			r := gin.New()
			r.GET("/short/:id", auth.Authenticated, func(c *gin.Context) { c.Status(http.StatusOK) })
			req := httptest.NewRequest(http.MethodGet, "/short/1", nil)
			if tt.header != nil {
				req.Header.Set("token", *tt.header)
			}
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)

			assert.Equal(t, tt.wantStatus, rec.Code)
			if tt.wantStatus == http.StatusUnauthorized {
				assert.JSONEq(t, `{"status":"error","message":["unauthorized"]}`, rec.Body.String())
			}

			if !tt.wantLogged {
				assert.Zero(t, logs.Len())
				return
			}
			if assert.Equal(t, 1, logs.Len()) {
				assert.Equal(t, map[string]interface{}{"method": "GET", "route": "/short/:id"}, logs.All()[0].ContextMap())
			}
		})
	}
}
