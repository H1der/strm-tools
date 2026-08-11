package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go-alist-strm/internal/services/logger"

	"github.com/gin-gonic/gin"
)

const (
	// UpdateSource 上游版本信息（原版项目仓库）
	UpdateSource = "https://raw.githubusercontent.com/tefuirZ/alist-strm/refs/heads/main/version.json"
)

type ToolsHandler struct {
	log *logger.Service
}

func NewToolsHandler(log *logger.Service) *ToolsHandler {
	return &ToolsHandler{log: log}
}

func (h *ToolsHandler) Register(r *gin.RouterGroup, auth gin.HandlerFunc) {
	g := r.Group("", auth)
	g.POST("/tools/replace-domain", h.replaceDomain)
	g.GET("/update/check", h.checkUpdate)
}

type replaceReq struct {
	TargetDirectory string `json:"target_directory" binding:"required"`
	OldDomain       string `json:"old_domain" binding:"required"`
	NewDomain       string `json:"new_domain" binding:"required"`
}

// replaceDomain 批量替换 .strm 文件中的域名（原版 replace_domain.py）
func (h *ToolsHandler) replaceDomain(c *gin.Context) {
	var req replaceReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数不完整"})
		return
	}
	st, err := os.Stat(req.TargetDirectory)
	if err != nil || !st.IsDir() {
		c.JSON(http.StatusBadRequest, gin.H{"error": "目标目录不存在或不是目录"})
		return
	}

	updated, skipped := 0, 0
	err = filepath.WalkDir(req.TargetDirectory, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if !strings.HasSuffix(strings.ToLower(d.Name()), ".strm") {
			return nil
		}
		content, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		if !strings.Contains(string(content), req.OldDomain) {
			skipped++
			return nil
		}
		newContent := strings.ReplaceAll(string(content), req.OldDomain, req.NewDomain)
		if err := os.WriteFile(p, []byte(newContent), 0o777); err != nil {
			return nil
		}
		updated++
		return nil
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "遍历目录失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": fmt.Sprintf("替换完成：更新 %d 个文件，跳过 %d 个", updated, skipped), "updated": updated, "skipped": skipped})
}

// checkUpdate 检查上游版本（原版 /about 的版本对比）
func (h *ToolsHandler) checkUpdate(c *gin.Context) {
	hc := &http.Client{Timeout: 10 * time.Second}
	resp, err := hc.Get(UpdateSource)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"latest": "", "error": "无法连接版本服务器"})
		return
	}
	defer resp.Body.Close()
	var v struct {
		Version string `json:"version"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&v); err != nil || v.Version == "" {
		c.JSON(http.StatusOK, gin.H{"latest": "", "error": "版本信息解析失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"latest": v.Version})
}
