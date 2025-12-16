package collab

import (
	"context"
	"fmt"
	"time"

	"github.com/vamotec/nebula/pkg/metrics"
	"github.com/vamotec/nebula/pkg/storage"
)

// LockManager 锁管理器
type LockManager struct {
	redis     *storage.RedisClient
	sessionID string
}

// NewLockManager 创建锁管理器
func NewLockManager(redis *storage.RedisClient, sessionID string) *LockManager {
	return &LockManager{
		redis:     redis,
		sessionID: sessionID,
	}
}

// AcquireLock 获取锁
func (m *LockManager) AcquireLock(userID, primPath string, ttl time.Duration) error {
	ctx := context.Background()
	key := fmt.Sprintf("lock:session:%s:prim:%s", m.sessionID, primPath)

	// 使用 Redis SETNX
	success, err := m.redis.Client().SetNX(ctx, key, userID, ttl).Result()
	if err != nil {
		metrics.CollabLockOperations.WithLabelValues("acquire", "error").Inc()
		return fmt.Errorf("failed to acquire lock: %w", err)
	}

	if !success {
		// 锁已被占用
		owner, _ := m.redis.Client().Get(ctx, key).Result()
		metrics.CollabLockOperations.WithLabelValues("acquire", "denied").Inc()
		return fmt.Errorf("prim locked by user: %s", owner)
	}

	metrics.CollabLockOperations.WithLabelValues("acquire", "success").Inc()
	metrics.CollabActivePrims.Inc()
	return nil
}

// ReleaseLock 释放锁
func (m *LockManager) ReleaseLock(userID, primPath string) error {
	ctx := context.Background()
	key := fmt.Sprintf("lock:session:%s:prim:%s", m.sessionID, primPath)

	// Lua 脚本保证原子性
	script := `
		if redis.call("GET", KEYS[1]) == ARGV[1] then
			return redis.call("DEL", KEYS[1])
		else
			return 0
		end
	`

	result, err := m.redis.Client().Eval(ctx, script, []string{key}, userID).Result()
	if err != nil {
		metrics.CollabLockOperations.WithLabelValues("release", "error").Inc()
		return fmt.Errorf("failed to release lock: %w", err)
	}

	if result == int64(0) {
		metrics.CollabLockOperations.WithLabelValues("release", "denied").Inc()
		return fmt.Errorf("lock not held by user: %s", userID)
	}

	metrics.CollabLockOperations.WithLabelValues("release", "success").Inc()
	metrics.CollabActivePrims.Dec()
	return nil
}

// HasLock 检查是否持有锁
func (m *LockManager) HasLock(userID, primPath string) bool {
	ctx := context.Background()
	key := fmt.Sprintf("lock:session:%s:prim:%s", m.sessionID, primPath)

	owner, err := m.redis.Client().Get(ctx, key).Result()
	if err != nil {
		return false
	}

	return owner == userID
}
