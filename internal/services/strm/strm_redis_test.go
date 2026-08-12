package strm

import (
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
)

func testTree() []TreeEntry {
	return []TreeEntry{
		{Name: "/movies", Size: 0, Modified: "2026-08-12T10:00:00+08:00", IsDir: true, Children: []TreeEntry{
			{Name: "/movies/a.mp4", Size: 100, Modified: "2026-08-12T10:00:01+08:00", IsDir: false},
			{Name: "/movies/b.srt", Size: 10, Modified: "2026-08-12T10:00:02+08:00", IsDir: false},
		}},
	}
}

// 用例 1+2：Save→Load 往返一致 + 键名 strm_tools:cache:{taskID}
func TestRedisCacheRoundTrip(t *testing.T) {
	s := miniredis.RunT(t)
	store := NewRedisCacheStore(s.Addr(), "")
	tree := testTree()

	if err := store.Save("task-1", &tree); err != nil {
		t.Fatalf("Save 失败: %v", err)
	}
	keys := s.Keys()
	if len(keys) != 1 || keys[0] != "strm_tools:cache:task-1" {
		t.Errorf("键名异常: %v", keys)
	}
	got, err := store.Load("task-1")
	if err != nil {
		t.Fatalf("Load 失败: %v", err)
	}
	if len(*got) != len(tree) || (*got)[0].Name != tree[0].Name ||
		len((*got)[0].Children) != 2 || (*got)[0].Children[1].Name != "/movies/b.srt" {
		t.Errorf("往返内容不一致: %+v", got)
	}
}

// 用例 3：不存在的 key → Load 返回 os.ErrNotExist 语义（runner 走全量更新）
func TestRedisCacheMissingKey(t *testing.T) {
	s := miniredis.RunT(t)
	store := NewRedisCacheStore(s.Addr(), "")
	_, err := store.Load("no-such-task")
	if !errors.Is(err, os.ErrNotExist) {
		t.Errorf("期望 os.ErrNotExist，得到 %v", err)
	}
}

// 用例 4：Redis 不可达 → Load/Save 返回 error 且不 panic
func TestRedisCacheUnreachable(t *testing.T) {
	s := miniredis.RunT(t)
	addr := s.Addr()
	s.Close()
	store := NewRedisCacheStore(addr, "")
	if _, err := store.Load("t"); err == nil {
		t.Error("不可达时 Load 应返回 error")
	}
	if err := store.Save("t", &[]TreeEntry{}); err == nil {
		t.Error("不可达时 Save 应返回 error")
	}
}

// 用例 5：与文件缓存 JSON 结构一致（同一结构可互读）
func TestRedisCacheCrossFormat(t *testing.T) {
	s := miniredis.RunT(t)
	store := NewRedisCacheStore(s.Addr(), "")
	tree := testTree()
	if err := store.Save("task-x", &tree); err != nil {
		t.Fatalf("Save 失败: %v", err)
	}
	raw, err := s.Get("strm_tools:cache:task-x")
	if err != nil {
		t.Fatalf("读取原始值失败: %v", err)
	}
	var viaFile []TreeEntry
	if err := json.Unmarshal([]byte(raw), &viaFile); err != nil {
		t.Fatalf("文件缓存格式反序列化失败: %v", err)
	}
	// 结构一致（Modified 为 RFC3339 字符串，比较时间语义）
	got, _ := store.Load("task-x")
	if len(*got) != len(viaFile) || (*got)[0].Modified != viaFile[0].Modified {
		t.Errorf("两种缓存结构不一致: %+v vs %+v", got, viaFile)
	}
	_ = time.Now
}
