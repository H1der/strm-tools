package strm

import (
	"context"
	"encoding/json"
	"errors"
	"os"

	"github.com/redis/go-redis/v9"
)

// RedisCacheStore Redis 目录树缓存：{key: strm_tools:cache:{task_id}}，无 TTL
// JSON 结构与文件缓存完全一致（TreeEntry 序列化相同），同一 taskID 两种缓存可互读
type RedisCacheStore struct {
	client *redis.Client
}

func NewRedisCacheStore(addr, password string) *RedisCacheStore {
	return &RedisCacheStore{
		client: redis.NewClient(&redis.Options{Addr: addr, Password: password}),
	}
}

func (s *RedisCacheStore) Close() error {
	return s.client.Close()
}

func (s *RedisCacheStore) key(taskID string) string {
	return "strm_tools:cache:" + taskID
}

// Load 读取目录树；key 不存在返回 os.ErrNotExist 语义（runner 判定走全量更新），
// 解析失败（脏数据）同样报错 → 全量更新 + Save 覆盖
func (s *RedisCacheStore) Load(taskID string) (*[]TreeEntry, error) {
	data, err := s.client.Get(context.Background(), s.key(taskID)).Bytes()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return nil, os.ErrNotExist
		}
		return nil, err
	}
	var tree []TreeEntry
	if err := json.Unmarshal(data, &tree); err != nil {
		return nil, err
	}
	return &tree, nil
}

// Save 写入目录树（无 TTL；目录树缓存需长期存在做增量对比，同文件缓存语义）
func (s *RedisCacheStore) Save(taskID string, tree *[]TreeEntry) error {
	data, err := json.Marshal(tree)
	if err != nil {
		return err
	}
	return s.client.Set(context.Background(), s.key(taskID), data, 0).Err()
}
