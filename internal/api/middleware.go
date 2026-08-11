package api

import (
	"net/http"
	"strings"

	"go-alist-strm/internal/auth"

	"github.com/gin-gonic/gin"
)

// JWTAuth 中间件：校验 Authorization: Bearer <token>
func JWTAuth(mgr *auth.Manager) gin.HandlerFunc {
	return func(c *gin.Context) {
		header := c.GetHeader("Authorization")
		if !strings.HasPrefix(header, "Bearer ") {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "未登录"})
			return
		}
		claims, err := mgr.Parse(strings.TrimPrefix(header, "Bearer "))
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "登录已过期，请重新登录"})
			return
		}
		c.Set("username", claims.Username)
		c.Next()
	}
}
