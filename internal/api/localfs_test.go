package api

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// localFSResp /api/local-fs 响应结构
type localFSResp struct {
	Path    string `json:"path"`
	Entries []struct {
		Name  string `json:"name"`
		IsDir bool   `json:"is_dir"`
		Path  string `json:"path"`
	} `json:"entries"`
}

// TestLocalFSRequiresAuth 未登录访问 /api/local-fs → 401
func TestLocalFSRequiresAuth(t *testing.T) {
	r, _ := newTestRouter(t, nil, nil)
	w := doReq(r, http.MethodGet, "/api/local-fs", "", nil)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("未登录应返回 401，实际 %d", w.Code)
	}
}

// TestLocalFSListDirsOnly 只列目录：同目录下的普通文件不返回
func TestLocalFSListDirsOnly(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub-dir")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "secret.txt"), []byte("top-secret"), 0o644); err != nil {
		t.Fatal(err)
	}

	r, token := newTestRouter(t, nil, nil)
	w := doReq(r, http.MethodGet, "/api/local-fs?path="+url.QueryEscape(dir), token, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("应返回 200，实际 %d: %s", w.Code, w.Body.String())
	}
	var resp localFSResp
	decodeJSON(t, w, &resp)
	if resp.Path != dir {
		t.Errorf("返回 path 应为 %q，实际 %q", dir, resp.Path)
	}
	if len(resp.Entries) != 1 || resp.Entries[0].Name != "sub-dir" {
		t.Fatalf("应只返回目录 sub-dir，实际 %+v", resp.Entries)
	}
	// 目录项必须带完整可回填的 path 且不含文件内容
	for _, e := range resp.Entries {
		if !e.IsDir {
			t.Errorf("不应返回非目录项: %+v", e)
		}
		if e.Path == "" {
			t.Errorf("目录项缺少 path: %+v", e)
		}
		if e.Name == "secret.txt" {
			t.Errorf("不应泄露文件名 secret.txt")
		}
	}
}

// TestLocalFSPathTraversal .. 越界：路径被 Clean 规范化，
// 只返回解析后真实目录的内容，且响应 path 不含 ../ 段
func TestLocalFSPathTraversal(t *testing.T) {
	base := t.TempDir()
	target := filepath.Join(base, "target")
	other := filepath.Join(base, "other")
	for _, d := range []string{target, other} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(target, "inside"), 0o755); err != nil {
		t.Fatal(err)
	}

	r, token := newTestRouter(t, nil, nil)
	// 注意：不能用 filepath.Join 拼接（Join 会先 Clean 掉 .. 段），
	// 必须发送含字面 .. 段的原始路径，才能真正验证服务端 sanitizeLocalPath 的 Clean 归一化。
	// target/../other → Clean 后 = other；返回的必须是 other 的内容，且 path 已规范化
	rawPath := target + string(filepath.Separator) + ".." + string(filepath.Separator) + "other"
	w := doReq(r, http.MethodGet, "/api/local-fs?path="+url.QueryEscape(rawPath), token, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("应返回 200，实际 %d: %s", w.Code, w.Body.String())
	}
	var resp localFSResp
	decodeJSON(t, w, &resp)
	if resp.Path != other {
		t.Errorf(".. 越界路径应被解析为 %q，实际 %q", other, resp.Path)
	}
	if len(resp.Entries) != 0 {
		t.Errorf("other 目录应为空，实际 %+v", resp.Entries)
	}
	// 子目录 path 中不允许出现 .. 段
	for _, e := range resp.Entries {
		if filepath.Base(filepath.Dir(e.Path)) == ".." {
			t.Errorf("返回路径不应含 .. 段: %q", e.Path)
		}
	}
}

// TestLocalFSNonexistent 目录不存在/路径是文件 → 400 明确报错
func TestLocalFSNonexistent(t *testing.T) {
	file := filepath.Join(t.TempDir(), "a-file")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, token := newTestRouter(t, nil, nil)

	for _, p := range []string{
		filepath.Join(t.TempDir(), "no-such-dir"),
		file, // 指向普通文件，只列目录时也应报错而非返回
	} {
		w := doReq(r, http.MethodGet, "/api/local-fs?path="+url.QueryEscape(p), token, nil)
		if w.Code != http.StatusBadRequest {
			t.Errorf("path=%q 应返回 400，实际 %d: %s", p, w.Code, w.Body.String())
		}
	}
}

// TestLocalFSRoot 空 path → 根节点：Windows 盘符 / 其他平台根目录子目录
func TestLocalFSRoot(t *testing.T) {
	r, token := newTestRouter(t, nil, nil)
	w := doReq(r, http.MethodGet, "/api/local-fs", token, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("根节点应返回 200，实际 %d: %s", w.Code, w.Body.String())
	}
	var resp localFSResp
	decodeJSON(t, w, &resp)
	if resp.Path != "" {
		t.Errorf("根节点 path 应为空串，实际 %q", resp.Path)
	}
	if runtime.GOOS == "windows" {
		// 至少应有 C:\ 盘符
		found := false
		for _, e := range resp.Entries {
			if e.Name == "C:\\" && e.Path == "C:\\" {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("Windows 根节点应包含 C:\\ 盘符，实际 %+v", resp.Entries)
		}
	} else if len(resp.Entries) == 0 {
		t.Error("非 Windows 根目录 / 应有子目录")
	}
}

// TestLocalFSNUL 含 NUL 字节的路径 → 400
func TestLocalFSNUL(t *testing.T) {
	r, token := newTestRouter(t, nil, nil)
	w := doReq(r, http.MethodGet, "/api/local-fs?path="+url.QueryEscape("C:\\foo\x00bar"), token, nil)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("NUL 路径应返回 400，实际 %d: %s", w.Code, w.Body.String())
	}
}
