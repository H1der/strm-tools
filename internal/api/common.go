package api

import (
	"context"
	"strconv"
	"strings"

	"strm-tools/internal/alist"

	"github.com/gin-gonic/gin"
)

// normalizeURL 统一 alist 地址：去尾部 /，无 http(s) 前缀时补 http://
func normalizeURL(u string) string {
	u = strings.TrimRight(strings.TrimSpace(u), "/")
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		u = "http://" + u
	}
	return u
}

// validateToken 用令牌验证 AList 连接（GET /api/me），成功返回用户名
func validateToken(ctx context.Context, url, token string) (string, error) {
	return alist.New(url, token).Validate(ctx)
}

// parseID 解析路径中的 uint 型 ID
func parseID(c *gin.Context) uint {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	return uint(id)
}
