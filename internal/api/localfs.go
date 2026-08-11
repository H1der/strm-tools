package api

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/gin-gonic/gin"
)

// LocalFSHandler 本地目录浏览（任务表单输出目录路径选择器用）
type LocalFSHandler struct{}

func NewLocalFSHandler() *LocalFSHandler {
	return &LocalFSHandler{}
}

func (h *LocalFSHandler) Register(r *gin.RouterGroup, auth gin.HandlerFunc) {
	g := r.Group("", auth)
	g.GET("/local-fs", h.list)
}

// list 本地目录浏览：GET /api/local-fs?path=...
// path 空 → Windows 返回盘符列表（如 C:\），非 Windows 返回根目录 "/" 的子目录；
// path 非空 → 规范化后 os.ReadDir 读取该目录并过滤目录项，子路径用 filepath.Join 规范化拼接。
// 安全：只返回目录名与路径，不读取文件内容；只做目录列举，无写操作；依赖登录认证（与现有 API 同级）。
func (h *LocalFSHandler) list(c *gin.Context) {
	path, err := sanitizeLocalPath(c.Query("path"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if path == "" {
		// 根节点：Windows 展示盘符，其他平台展示根目录子目录
		if runtime.GOOS == "windows" {
			c.JSON(http.StatusOK, gin.H{"path": "", "entries": listWindowsDrives()})
			return
		}
		entries, err := listDirs("/")
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "读取根目录失败: " + err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"path": "", "entries": entries})
		return
	}

	entries, err := listDirs(path)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "读取目录失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"path": path, "entries": entries})
}

// sanitizeLocalPath 规范化路径参数（防注入）：
//   - 空串 → 返回 ""，表示根节点（Windows 盘符列表 / 其他平台根目录）；
//   - 拒绝 NUL 字节（防截断注入，os.ReadDir 遇到 NUL 也会报错，这里提前给出明确 400）；
//   - filepath.Clean 消除 "../" 等冗余段与重复分隔符，保证返回的 path 是解析后的真实目录，
//     不会携带 ../ 段、也不会因拼接越界到未预期位置；
//   - 相对路径统一按服务器当前工作目录解析为绝对路径，保证返回的 path 可再次作为入参浏览。
func sanitizeLocalPath(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if strings.ContainsRune(raw, '\x00') {
		return "", errors.New("路径参数非法")
	}
	p := filepath.Clean(raw)
	if !filepath.IsAbs(p) {
		abs, err := filepath.Abs(p)
		if err != nil {
			return "", errors.New("路径解析失败")
		}
		p = abs
	}
	return p, nil
}

// listDirs 列出目录下的子目录项（含完整路径），目录不存在/无权限时返回错误
func listDirs(dir string) ([]gin.H, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := make([]gin.H, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			continue // 路径选择器只列目录
		}
		out = append(out, gin.H{
			"name":   e.Name(),
			"is_dir": true,
			"path":   filepath.Join(dir, e.Name()),
		})
	}
	return out, nil
}

// listWindowsDrives 枚举本机存在的盘符（如 C:\、D:\），path 即盘符本身
func listWindowsDrives() []gin.H {
	var out []gin.H
	for letter := 'A'; letter <= 'Z'; letter++ {
		vol := string(letter) + ":\\"
		if _, err := os.Stat(vol); err == nil {
			out = append(out, gin.H{"name": vol, "is_dir": true, "path": vol})
		}
	}
	return out
}
