package download

import (
	"io"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

// Task 单个下载任务
type Task struct {
	URL      string // alist /d/ 下载链接
	LocalDir string
	FileName string // 解码后的本地文件名
	Size     int64  // 期望大小（原版仅用于日志，不强制校验）
	// SizeEqSkip 增量跳过大小：本地已存在且大小与之相等时跳过下载（strm 复制模式用）。
	// 0 = 保持旧语义（本地已存在即跳过），strm_creation 的下载任务不传该字段，行为完全不变
	SizeEqSkip int64
}

// Queue 下载队列：channel + worker goroutine
type Queue struct {
	ch     chan Task
	minInt int
	maxInt int
	wg     sync.WaitGroup
	done   chan struct{}
	once   sync.Once
	OnDone func(downloaded bool, err error) // 每完成一个任务回调
}

// NewQueue 创建队列，workers 个并发下载
func NewQueue(workers, minInterval, maxInterval int) *Queue {
	q := &Queue{
		ch:     make(chan Task, 1024),
		minInt: minInterval,
		maxInt: maxInterval,
		done:   make(chan struct{}),
	}
	for i := 0; i < workers; i++ {
		q.wg.Add(1)
		go q.worker()
	}
	return q
}

func (q *Queue) Add(t Task) {
	select {
	case q.ch <- t:
	case <-q.done:
	}
}

// Close 关闭队列并等待全部下载完成（幂等）
func (q *Queue) Close() {
	q.once.Do(func() {
		close(q.ch)
		q.wg.Wait()
	})
}

// worker 逐个处理下载任务，间隔随机（原版 download_files_with_interval）
func (q *Queue) worker() {
	defer q.wg.Done()
	for t := range q.ch {
		downloaded, err := DownloadFile(&t)
		if q.OnDone != nil {
			q.OnDone(downloaded, err)
		}
		interval := 0
		if q.maxInt > 0 {
			if q.maxInt < q.minInt {
				q.minInt, q.maxInt = q.maxInt, q.minInt
			}
			interval = rand.Intn(q.maxInt-q.minInt+1) + q.minInt
		}
		select {
		case <-time.After(time.Duration(interval) * time.Second):
		case <-q.done:
			return
		}
	}
}

var hc = &http.Client{Timeout: 10 * time.Minute}

// DownloadFile 下载单个文件（原版 download_file：HTTP GET + basic auth）
// token 模式下 alist /d/ 路由不认 token 认证，改为匿名 GET，与播放器访问 .strm 的行为一致；
// 若日后需要登录态下载，可用 POST /api/fs/get 取 raw_url 签名直链作为增强（本次不做）。
// 返回 true 表示本次实际下载
func DownloadFile(t *Task) (bool, error) {
	localPath := filepath.Join(t.LocalDir, t.FileName)
	if st, err := os.Stat(localPath); err == nil {
		if t.SizeEqSkip > 0 {
			// strm 复制模式增量语义（taosync 普通模式同款）：大小相等 → 跳过；不等 → 覆盖下载
			if st.Size() == t.SizeEqSkip {
				return false, nil
			}
		} else {
			// 旧语义（strm_creation 不传 SizeEqSkip）：本地已存在即跳过，行为零变化
			return false, nil
		}
	}

	req, err := http.NewRequest(http.MethodGet, t.URL, nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("User-Agent", "strm-tools/0.1")

	resp, err := hc.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 2048))
		return false, &HTTPError{Code: resp.StatusCode, URL: t.URL}
	}

	f, err := os.Create(localPath)
	if err != nil {
		return false, err
	}
	_, copyErr := io.Copy(f, resp.Body)
	f.Close()
	if copyErr != nil {
		os.Remove(localPath)
		return false, copyErr
	}
	_ = os.Chmod(localPath, 0o777)
	return true, nil
}

// HTTPError 下载失败状态
type HTTPError struct {
	Code int
	URL  string
}

func (e *HTTPError) Error() string {
	return "下载失败: " + e.URL + " HTTP " + strconv.Itoa(e.Code)
}
