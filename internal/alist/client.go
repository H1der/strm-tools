package alist

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Client alist 管理 API（JWT 登录 + 强制刷新目录）
type Client struct {
	baseURL  string
	username string
	password string
	token    string
	hc       *http.Client
}

func New(baseURL, username, password string) *Client {
	return &Client{
		baseURL:  strings.TrimRight(baseURL, "/"),
		username: username,
		password: password,
		hc:       &http.Client{Timeout: 60 * time.Second},
	}
}

// Login 获取 JWT token（POST /api/auth/login）
func (c *Client) Login(ctx context.Context) error {
	payload, _ := json.Marshal(map[string]string{
		"username": c.username,
		"password": c.password,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/auth/login", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))

	var out struct {
		Code int `json:"code"`
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return fmt.Errorf("解析登录响应失败: %w", err)
	}
	if out.Code != 200 || out.Data.Token == "" {
		return fmt.Errorf("alist 登录失败: %s", strings.TrimSpace(string(body)))
	}
	c.token = out.Data.Token
	return nil
}

// Token 返回已获取的 JWT（供需要 token 的下载链接使用）
func (c *Client) Token() string {
	return c.token
}

// RefreshDir 强制刷新目录缓存（POST /api/fs/list {path, refresh:true}）
func (c *Client) RefreshDir(ctx context.Context, path string) error {
	payload, _ := json.Marshal(map[string]any{
		"path":    path,
		"refresh": true,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/fs/list", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.token)

	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))

	var out struct {
		Code int `json:"code"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return fmt.Errorf("解析刷新响应失败: %w", err)
	}
	if out.Code != 200 {
		return fmt.Errorf("刷新目录失败 (%s): %s", path, strings.TrimSpace(string(body)))
	}
	return nil
}
