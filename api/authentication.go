package api

import (
	"crypto/sha256"
	"crypto/subtle"
	"net/http"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/doutorfinancas/pun-sho/api/response"
)

type AuthenticationMiddleware struct {
	log       *zap.Logger
	token     string
	nextToken string
}

// NewAuthenticationMiddleware accepts either token. nextToken is optional and only set while rotating.
func NewAuthenticationMiddleware(log *zap.Logger, token, nextToken string) *AuthenticationMiddleware {
	if token == "" && nextToken == "" {
		log.Warn("neither AUTH_TOKEN nor AUTH_TOKEN_NEXT is set, every API request will be refused")
	}

	return &AuthenticationMiddleware{
		log:       log,
		token:     token,
		nextToken: nextToken,
	}
}

func (a *AuthenticationMiddleware) Authenticated(c *gin.Context) {
	token := c.GetHeader("token")

	isCurrent := tokenMatches(token, a.token)
	isNext := tokenMatches(token, a.nextToken)

	if !isCurrent && !isNext {
		c.AbortWithStatusJSON(http.StatusUnauthorized, response.NewFailure("unauthorized"))
		return
	}

	if a.nextToken != "" && !isNext {
		a.log.Info("request authenticated with AUTH_TOKEN while AUTH_TOKEN_NEXT is set",
			zap.String("method", c.Request.Method),
			zap.String("route", c.FullPath()),
		)
	}

	c.Next()
}

// tokenMatches compares digests, so that the time taken doesn't reveal the token's length either.
func tokenMatches(given, configured string) bool {
	if configured == "" {
		return false
	}

	g, w := sha256.Sum256([]byte(given)), sha256.Sum256([]byte(configured))

	return subtle.ConstantTimeCompare(g[:], w[:]) == 1
}
