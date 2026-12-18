package strm

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// 检测调度停滞，避免把写入 4200 个目录的磁盘耗时当作死锁。
type progressLister struct {
	*mockDirLister
	timer *time.Timer
}

func (l progressLister) List(ctx context.Context, dir string) ([]Entry, error) {
	l.timer.Reset(15 * time.Second)
	return l.mockDirLister.List(ctx, dir)
}

func TestTraverseWideDirectoryCompletes(t *testing.T) {
	const children = 4200
	mock := &mockDirLister{dirs: map[string][]Entry{}}
	for i := 0; i < children; i++ {
		name := fmt.Sprintf("s%04d", i)
		mock.dirs["/m"] = append(mock.dirs["/m"], Entry{Name: name, Href: "/m/" + name, IsDir: true})
	}
	cfg := &ConfigForTraverse{RootPath: "/m", TargetDirectory: t.TempDir(), Concurrency: 1}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	timer := time.AfterFunc(15*time.Second, cancel)
	defer timer.Stop()
	tree, err := Traverse(ctx, progressLister{mock, timer}, "/m", cfg, testSettings(), &RunnerStats{}, nil, map[string]bool{}, noopLogf)
	if err != nil || ctx.Err() != nil || len(mock.calls) != children+1 || len(tree) != children {
		t.Fatalf("visited %d/%d directories, tree=%d, traversal=%v, context=%v", len(mock.calls), children+1, len(tree), err, ctx.Err())
	}
	entries, err := os.ReadDir(cfg.TargetDirectory)
	if err != nil || len(entries) != children {
		t.Fatalf("local directories=%d want=%d, err=%v", len(entries), children, err)
	}
}

func TestRegenerateOnlyMissingFiles(t *testing.T) {
	const root = "/m"
	out := t.TempDir()
	leaf := filepath.Join(out, "Show", "Season")
	if err := os.MkdirAll(leaf, 0755); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(out, "root.strm"), filepath.Join(leaf, "keep.strm"), filepath.Join(leaf, "sub.srt")} {
		if err := os.WriteFile(p, []byte("existing local data"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	mock := &mockDirLister{dirs: map[string][]Entry{
		root:             {{Name: "root.mkv", Href: "/m/root.mkv"}, {Name: "Show", Href: "/m/Show", IsDir: true}},
		"/m/Show":        {{Name: "Season", Href: "/m/Show/Season", IsDir: true}},
		"/m/Show/Season": {{Name: "keep.mkv", Href: "/m/Show/Season/keep.mkv"}, {Name: "missing.mkv", Href: "/m/Show/Season/missing.mkv"}, {Name: "sub.srt", Href: "/m/Show/Season/sub.srt"}},
	}}
	cfg := &ConfigForTraverse{RootPath: root, TargetDirectory: out, DownloadEnabled: true}
	settings := testSettings()
	stats := &RunnerStats{}
	var downloads atomic.Int64
	hooks := &TraverseHooks{OnVideo: func(e *Entry, dir string, existing map[string]bool) error {
		return CreateStrm(mock, e, settings, dir, existing, stats, noopLogf)
	}, OnDownload: func(e *Entry, dir string) error { downloads.Add(1); return nil }}
	tree, err := Traverse(context.Background(), mock, root, cfg, settings, stats, hooks, map[string]bool{}, noopLogf)
	if err != nil {
		t.Fatal(err)
	}
	if stats.StrmExisting.Load() != 2 || stats.StrmCreated.Load() != 1 || downloads.Load() != 0 {
		t.Fatalf("existing=%d created=%d queued downloads=%d", stats.StrmExisting.Load(), stats.StrmCreated.Load(), downloads.Load())
	}
	for _, p := range []string{filepath.Join(out, "root.strm"), filepath.Join(leaf, "keep.strm")} {
		data, err := os.ReadFile(p)
		if err != nil || string(data) != "existing local data" {
			t.Fatalf("existing file changed: %s %v", p, err)
		}
	}
	data, err := os.ReadFile(filepath.Join(leaf, "missing.strm"))
	if err != nil || string(data) != "http://mock/m/Show/Season/missing.mkv" {
		t.Fatalf("missing STRM: %q %v", data, err)
	}
	if len(tree[1].Children[0].Children) != 3 {
		t.Fatal("remote cache lost a locally present attachment")
	}
	if err := os.Remove(filepath.Join(leaf, "sub.srt")); err != nil {
		t.Fatal(err)
	}
	cfg.ReuseUnchanged, cfg.PrevTree = true, &tree
	_, err = Traverse(context.Background(), mock, root, cfg, settings, stats, hooks, map[string]bool{}, noopLogf)
	if err != nil || downloads.Load() != 1 || mock.callsOf("/m/Show/Season") != 1 {
		t.Fatalf("cached subtitle repair: queued=%d remote lists=%d err=%v", downloads.Load(), mock.callsOf("/m/Show/Season"), err)
	}
}

func TestCompareTreesDeepChange(t *testing.T) {
	before := []TreeEntry{{Name: "/show", IsDir: true, Children: []TreeEntry{{Name: "/show/old.mkv"}}}}
	after := []TreeEntry{{Name: "/show", IsDir: true, Children: []TreeEntry{{Name: "/show/renamed.mkv"}}}}
	if CompareTrees(&before, &after) {
		t.Fatal("nested rename hidden by unchanged parent metadata")
	}
}
