package download

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

// fakeServer 假 alist /d/ 下载服务：按路径返回内容并计数请求次数
func fakeServer(t *testing.T, files map[string]string) (*httptest.Server, *atomic.Int64) {
	t.Helper()
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		content, ok := files[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(content))
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

// 用例 1：本地不存在 → 实际下载，内容落盘
func TestDownloadFileNotExists(t *testing.T) {
	srv, hits := fakeServer(t, map[string]string{"/d/movies/a.strm": "strm-content-v1"})
	hits.Store(0)
	dir := t.TempDir()
	ok, err := DownloadFile(&Task{
		URL:      srv.URL + "/d/movies/a.strm",
		LocalDir: dir,
		FileName: "a.strm",
		Size:     int64(len("strm-content-v1")),
	})
	if err != nil {
		t.Fatalf("下载失败: %v", err)
	}
	if !ok {
		t.Error("本地不存在时应实际下载")
	}
	data, err := os.ReadFile(filepath.Join(dir, "a.strm"))
	if err != nil {
		t.Fatalf("读取下载文件失败: %v", err)
	}
	if string(data) != "strm-content-v1" {
		t.Errorf("文件内容 = %q，期望 %q", data, "strm-content-v1")
	}
	if hits.Load() != 1 {
		t.Errorf("请求次数 = %d，期望 1", hits.Load())
	}
}

// 用例 2：存在 + 大小相等 + SizeEqSkip=大小 → 跳过（不请求远端）
func TestDownloadFileSkipOnSizeEqual(t *testing.T) {
	srv, hits := fakeServer(t, map[string]string{"/d/movies/a.strm": "strm-content-v1"})
	dir := t.TempDir()
	path := filepath.Join(dir, "a.strm")
	if err := os.WriteFile(path, []byte("strm-content-v1"), 0o777); err != nil {
		t.Fatal(err)
	}
	ok, err := DownloadFile(&Task{
		URL:        srv.URL + "/d/movies/a.strm",
		LocalDir:   dir,
		FileName:   "a.strm",
		Size:       int64(len("strm-content-v1")),
		SizeEqSkip: int64(len("strm-content-v1")),
	})
	if err != nil {
		t.Fatalf("下载失败: %v", err)
	}
	if ok {
		t.Error("大小相等时应跳过，不实际下载")
	}
	if hits.Load() != 0 {
		t.Errorf("大小相等跳过时不应请求远端，实际 %d 次", hits.Load())
	}
	data, _ := os.ReadFile(path)
	if string(data) != "strm-content-v1" {
		t.Errorf("跳过时文件内容不应变化: %q", data)
	}
}

// 用例 3：存在 + 大小不等 + SizeEqSkip=远端大小 → 覆盖下载
func TestDownloadFileOverwriteOnSizeDiff(t *testing.T) {
	srv, hits := fakeServer(t, map[string]string{"/d/movies/a.strm": "strm-content-v2-longer"})
	dir := t.TempDir()
	path := filepath.Join(dir, "a.strm")
	if err := os.WriteFile(path, []byte("old-short"), 0o777); err != nil {
		t.Fatal(err)
	}
	ok, err := DownloadFile(&Task{
		URL:        srv.URL + "/d/movies/a.strm",
		LocalDir:   dir,
		FileName:   "a.strm",
		Size:       int64(len("strm-content-v2-longer")),
		SizeEqSkip: int64(len("strm-content-v2-longer")),
	})
	if err != nil {
		t.Fatalf("下载失败: %v", err)
	}
	if !ok {
		t.Error("大小不等时应覆盖下载")
	}
	if hits.Load() != 1 {
		t.Errorf("覆盖下载请求次数 = %d，期望 1", hits.Load())
	}
	data, _ := os.ReadFile(path)
	if string(data) != "strm-content-v2-longer" {
		t.Errorf("覆盖后文件内容 = %q，期望 %q", data, "strm-content-v2-longer")
	}
}

// 用例 4：存在 + SizeEqSkip=0 → 旧语义（存在即跳过，不比较大小）
func TestDownloadFileSizeEqSkipZeroOldSemantics(t *testing.T) {
	srv, hits := fakeServer(t, map[string]string{"/d/movies/a.strm": "strm-content-v2-longer"})
	dir := t.TempDir()
	path := filepath.Join(dir, "a.strm")
	// 本地内容与远端不同且大小不等，但 SizeEqSkip 未传（0）→ 保持旧语义跳过
	if err := os.WriteFile(path, []byte("old-short"), 0o777); err != nil {
		t.Fatal(err)
	}
	ok, err := DownloadFile(&Task{
		URL:      srv.URL + "/d/movies/a.strm",
		LocalDir: dir,
		FileName: "a.strm",
		Size:     int64(len("strm-content-v2-longer")),
	})
	if err != nil {
		t.Fatalf("下载失败: %v", err)
	}
	if ok {
		t.Error("SizeEqSkip=0 时应保持旧语义：本地已存在即跳过")
	}
	if hits.Load() != 0 {
		t.Errorf("旧语义跳过时不应请求远端，实际 %d 次", hits.Load())
	}
}

// 用例 5：远端 404 → HTTPError（失败计数用）
func TestDownloadFileHTTPError(t *testing.T) {
	srv, _ := fakeServer(t, map[string]string{})
	_, err := DownloadFile(&Task{
		URL:      srv.URL + "/d/missing.strm",
		LocalDir: t.TempDir(),
		FileName: "missing.strm",
	})
	if err == nil {
		t.Fatal("远端 404 应返回错误")
	}
	he, ok := err.(*HTTPError)
	if !ok {
		t.Fatalf("错误类型 = %T，期望 *HTTPError", err)
	}
	if he.Code != http.StatusNotFound {
		t.Errorf("错误码 = %d，期望 404", he.Code)
	}
}
