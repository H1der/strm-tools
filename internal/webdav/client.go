package webdav

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Entry PROPFIND 返回的一个条目
type Entry struct {
	Href     string    // 服务器返回的原始路径（URL 编码，目录以 / 结尾）
	Name     string    // 解码后的 basename
	Size     int64     // 字节
	Modified time.Time
	IsDir    bool
}

// Client 轻量 WebDAV 客户端（仅需列目录），行为对齐原版 easywebdav
type Client struct {
	baseURL  string // http://host:port
	username string
	password string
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

// List PROPFIND Depth=1 列出目录下的条目（不含目录自身）
func (c *Client) List(ctx context.Context, path string) ([]Entry, error) {
	body := `<?xml version="1.0" encoding="utf-8"?>
<D:propfind xmlns:D="DAV:"><D:allprop/></D:propfind>`
	req, err := http.NewRequestWithContext(ctx, "PROPFIND", c.baseURL+path, bytes.NewBufferString(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Depth", "1")
	req.Header.Set("Content-Type", "application/xml")
	req.Header.Set("User-Agent", "go-alist-strm/0.1")
	req.SetBasicAuth(c.username, c.password)

	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusMultiStatus && resp.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return nil, fmt.Errorf("PROPFIND %s: HTTP %d: %s", path, resp.StatusCode, strings.TrimSpace(string(data)))
	}

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	return parseMultistatus(data, path)
}

type multistatus struct {
	XMLName   xml.Name   `xml:"DAV: multistatus"`
	Responses []response `xml:"response"`
}

type response struct {
	Href     string     `xml:"href"`
	Propstat []propstat `xml:"propstat"`
}

type propstat struct {
	Status string `xml:"status"`
	Prop   prop   `xml:"prop"`
}

type prop struct {
	ResourceType struct {
		Collection *struct{} `xml:"collection"`
	} `xml:"resourcetype"`
	GetContentLength string `xml:"getcontentlength"`
	GetLastModified  string `xml:"getlastmodified"`
}

func parseMultistatus(data []byte, requestedPath string) ([]Entry, error) {
	var ms multistatus
	if err := xml.Unmarshal(data, &ms); err != nil {
		return nil, fmt.Errorf("解析 PROPFIND 响应失败: %w", err)
	}

	entries := make([]Entry, 0, len(ms.Responses))
	for _, r := range ms.Responses {
		href := r.Href
		if href == "" {
			continue
		}
		// 跳过目录自身
		if strings.TrimSuffix(href, "/") == strings.TrimSuffix(requestedPath, "/") {
			continue
		}
		// 取 200 状态的属性
		var p prop
		for _, ps := range r.Propstat {
			if strings.Contains(ps.Status, "200") {
				p = ps.Prop
				break
			}
		}
		isDir := p.ResourceType.Collection != nil || strings.HasSuffix(href, "/")
		size := int64(0)
		if p.GetContentLength != "" {
			fmt.Sscanf(p.GetContentLength, "%d", &size)
		}
		decoded, err := url.PathUnescape(strings.TrimRight(href, "/"))
		if err != nil {
			decoded = href
		}
		base := decoded
		if idx := strings.LastIndex(decoded, "/"); idx >= 0 {
			base = decoded[idx+1:]
		}
		entries = append(entries, Entry{
			Href:     href,
			Name:     base,
			Size:     size,
			Modified: parseHTTPDate(p.GetLastModified),
			IsDir:    isDir,
		})
	}
	return entries, nil
}

// 兼容常见 HTTP 日期格式
func parseHTTPDate(s string) time.Time {
	for _, layout := range []string{
		time.RFC1123,
		time.RFC1123Z,
		"Mon, 02 Jan 2006 15:04:05 MST",
		time.RFC3339,
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

// DownloadURL 生成 alist /d/ 下载链接（对齐原版：href 去掉 /dav 前缀后加 /d）
func (c *Client) DownloadURL(path string) string {
	clean := strings.ReplaceAll(path, "/dav", "")
	return c.baseURL + "/d" + clean
}
