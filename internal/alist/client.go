package alist

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"strm-tools/internal/services/strm"
)

// Client alist 管理 API（token 认证，列目录 + 强制刷新目录）
type Client struct {
	baseURL string
	token   string
	hc      *http.Client
}

// New 创建客户端，token 从 AList 管理 - 设置 - 其他 中复制
func New(baseURL, token string) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		token:   token,
		hc:      &http.Client{Timeout: 60 * time.Second},
	}
}

// req 统一请求出口：带 Authorization 令牌头（AList 设置-其他中的令牌，不带 Bearer 前缀，同 taosync），解析 {code, message, data}；code != 200 报错
func (c *Client) req(ctx context.Context, method, apiPath string, body any) (json.RawMessage, error) {
	var payload io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		payload = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+apiPath, payload)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", c.token)

	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))

	var out struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("解析 alist 响应失败: %w", err)
	}
	if out.Code != 200 {
		if out.Code == 401 {
			return nil, fmt.Errorf("令牌无效或未授权: %s", out.Message)
		}
		return nil, fmt.Errorf("alist 请求失败 (code %d): %s", out.Code, out.Message)
	}
	return out.Data, nil
}

// Validate 验证令牌并返回对应用户名（GET /api/me）
func (c *Client) Validate(ctx context.Context) (string, error) {
	data, err := c.req(ctx, http.MethodGet, "/api/me", nil)
	if err != nil {
		return "", err
	}
	var me struct {
		Username string `json:"username"`
	}
	if err := json.Unmarshal(data, &me); err != nil {
		return "", fmt.Errorf("解析 /api/me 响应失败: %w", err)
	}
	if me.Username == "" {
		return "", fmt.Errorf("令牌验证失败：未返回用户名")
	}
	return me.Username, nil
}

// apiPath 将遍历路径（URL 编码）转为 alist API 路径（解码、去尾 /）
// 兼容旧数据：历史 root_path 带 /dav 前缀，TrimPrefix 后原样通过
func apiPath(path string) string {
	p := strings.TrimPrefix(path, "/dav")
	if decoded, err := url.PathUnescape(p); err == nil {
		p = decoded
	}
	return strings.TrimSuffix(p, "/")
}

// escapePath 按路径段转义（分隔符 / 保持真实字符，与 WebDAV href 语义一致）
func escapePath(p string) string {
	parts := strings.Split(p, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	return strings.Join(parts, "/")
}

// List 通过 alist HTTP API 分页列出目录（取代 WebDAV PROPFIND）
// path 为 strm.Traverse 传入的 URL 编码路径（无 /dav 前缀）；返回条目 Href 同规则，保证递归与下载正确
func (c *Client) List(ctx context.Context, path string) ([]strm.Entry, error) {
	reqPath := apiPath(path)
	entries := make([]strm.Entry, 0)
	for page := 1; ; page++ {
		data, err := c.req(ctx, http.MethodPost, "/api/fs/list", map[string]any{
			"path":     reqPath,
			"page":     page,
			"per_page": 1000,
		})
		if err != nil {
			return nil, err
		}
		var out struct {
			Content []struct {
				Name     string `json:"name"`
				IsDir    bool   `json:"is_dir"`
				Size     int64  `json:"size"`
				Modified string `json:"modified"`
			} `json:"content"`
		}
		if err := json.Unmarshal(data, &out); err != nil {
			return nil, fmt.Errorf("解析目录列表响应失败: %w", err)
		}
		// 分页保护：content 为空即终止，不依赖服务端 total
		if len(out.Content) == 0 {
			break
		}
		for _, it := range out.Content {
			entries = append(entries, strm.Entry{
				Href:     escapePath(reqPath + "/" + it.Name),
				Name:     it.Name,
				Size:     it.Size,
				Modified: parseModified(it.Modified),
				IsDir:    it.IsDir,
			})
		}
	}
	return entries, nil
}

// parseModified 解析 alist RFC3339(Nano) 修改时间，失败回退零值
func parseModified(s string) time.Time {
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t
	}
	return time.Time{}
}

// DownloadURL 生成 alist /d/ 下载链接（TrimPrefix 修正 ReplaceAll 误删路径中含 dav 子串的缺陷）
func (c *Client) DownloadURL(path string) string {
	return c.baseURL + "/d" + strings.TrimPrefix(path, "/dav")
}

// RefreshDir 强制刷新目录缓存（POST /api/fs/list {path, refresh:true}）
func (c *Client) RefreshDir(ctx context.Context, path string) error {
	_, err := c.req(ctx, http.MethodPost, "/api/fs/list", map[string]any{
		"path":    apiPath(path),
		"refresh": true,
	})
	return err
}
