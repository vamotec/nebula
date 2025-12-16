package collab

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/vamotec/nebula/pkg/metrics"
	"github.com/vamotec/nebula/pkg/storage"
	"github.com/vamotec/nebula/pkg/usd"
	"go.uber.org/zap"
)

// Engine USD 协同引擎
type Engine struct {
	storage          *storage.MinIOStorage
	redis            *storage.RedisClient
	sessions         map[string]*Session
	sessionsMux      sync.RWMutex
	logger           *zap.Logger
	subscriptions    map[string]context.CancelFunc // sessionID -> cancel function
	subscriptionsMux sync.RWMutex
	conflictDetector *ConflictDetector
	wsHub            WebSocketHub  // WebSocket Hub 接口
	usdExecutor      *usd.Executor // USD 脚本执行器
}

// WebSocketHub WebSocket Hub 接口（避免循环依赖）
type WebSocketHub interface {
	BroadcastDelta(sessionID, authorID string, delta *usd.Delta)
}

// NewEngine 创建协同引擎
func NewEngine(
	storage *storage.MinIOStorage,
	redis *storage.RedisClient,
	logger *zap.Logger,
) *Engine {
	return &Engine{
		storage:          storage,
		redis:            redis,
		sessions:         make(map[string]*Session),
		subscriptions:    make(map[string]context.CancelFunc),
		logger:           logger,
		conflictDetector: NewConflictDetector(redis, logger),
		usdExecutor:      usd.NewExecutor(logger),
	}
}

// SetWebSocketHub 设置 WebSocket Hub（避免循环依赖）
func (e *Engine) SetWebSocketHub(hub WebSocketHub) {
	e.wsHub = hub
}

// CreateSession 创建协同会话
func (e *Engine) CreateSession(stageURL string, userIDs []string) (*Session, error) {
	sessionID := uuid.New().String()

	session := &Session{
		ID:           sessionID,
		StageURL:     stageURL,
		BaseLayers:   []string{stageURL},
		UserLayers:   make(map[string]string),
		Participants: make(map[string]*User),
		LockManager:  NewLockManager(e.redis, sessionID),
		CreatedAt:    time.Now(),
	}

	ctx := context.Background()

	// 为每个用户创建编辑层
	for _, userID := range userIDs {
		userLayer := fmt.Sprintf("sessions/%s/user_%s.usd", sessionID, userID)
		session.UserLayers[userID] = userLayer
		session.Participants[userID] = &User{
			ID:       userID,
			JoinedAt: time.Now(),
		}

		// 创建初始 USD Layer 文件
		if err := e.createUserLayer(ctx, userLayer, userID); err != nil {
			e.logger.Error("failed to create user layer",
				zap.String("user_id", userID),
				zap.String("layer_path", userLayer),
				zap.Error(err),
			)
			// 继续处理其他用户，但记录错误
		}
	}

	e.sessionsMux.Lock()
	e.sessions[sessionID] = session
	e.sessionsMux.Unlock()

	// 自动启动 Redis Pub/Sub 订阅
	e.startSessionSubscription(sessionID)

	e.logger.Info("session created",
		zap.String("session_id", sessionID),
		zap.String("stage_url", stageURL),
		zap.Int("users", len(userIDs)),
	)

	metrics.CollabSessions.Inc()

	return session, nil
}

// GetSession 获取会话
func (e *Engine) GetSession(sessionID string) (*Session, error) {
	e.sessionsMux.RLock()
	defer e.sessionsMux.RUnlock()

	session, exists := e.sessions[sessionID]
	if !exists {
		return nil, fmt.Errorf("session not found: %s", sessionID)
	}

	return session, nil
}

// JoinSession 加入会话
func (e *Engine) JoinSession(sessionID, userID string) (string, error) {
	session, err := e.GetSession(sessionID)
	if err != nil {
		return "", err
	}

	// 创建用户编辑层
	userLayer := fmt.Sprintf("sessions/%s/user_%s.usd", sessionID, userID)
	session.UserLayers[userID] = userLayer
	session.Participants[userID] = &User{
		ID:       userID,
		JoinedAt: time.Now(),
	}

	e.logger.Info("user joined session",
		zap.String("session_id", sessionID),
		zap.String("user_id", userID),
	)

	return userLayer, nil
}

// ApplyDelta 应用 USD 变更
func (e *Engine) ApplyDelta(sessionID, userID string, delta *usd.Delta) error {
	startTime := time.Now()
	e.logger.Info("applying delta",
		zap.String("session_id", sessionID),
		zap.String("user_id", userID),
		zap.Int("changes", len(delta.Changes)),
	)

	// 获取会话
	session, err := e.GetSession(sessionID)
	if err != nil {
		metrics.CollabDeltaOperations.WithLabelValues("apply", "error").Inc()
		return fmt.Errorf("session not found: %w", err)
	}

	// 步骤1: 验证锁 - 检查用户是否持有所有要修改的 Prim 的锁
	for _, change := range delta.Changes {
		if !session.LockManager.HasLock(userID, change.PrimPath) {
			e.logger.Warn("lock validation failed",
				zap.String("user_id", userID),
				zap.String("prim_path", change.PrimPath),
			)
			metrics.CollabDeltaOperations.WithLabelValues("apply", "lock_denied").Inc()
			return fmt.Errorf("user %s does not hold lock for prim %s", userID, change.PrimPath)
		}
	}

	// 设置 Delta 时间戳和作者
	delta.Timestamp = time.Now()
	delta.Author = userID

	// 步骤2: 冲突检测（阶段2）
	conflicts, err := e.conflictDetector.DetectConflicts(sessionID, delta)
	if err != nil {
		e.logger.Error("failed to detect conflicts",
			zap.String("session_id", sessionID),
			zap.Error(err),
		)
		// 冲突检测失败不阻止操作，继续执行
	}

	// 如果有冲突，使用属性级别合并策略解决
	resolvedDelta := delta
	if len(conflicts) > 0 {
		e.logger.Warn("conflicts detected, resolving",
			zap.String("session_id", sessionID),
			zap.Int("conflict_count", len(conflicts)),
		)

		resolvedDelta, err = e.conflictDetector.ResolveConflicts(sessionID, delta, conflicts, MergeStrategyAttributeLevel)
		if err != nil {
			metrics.CollabDeltaOperations.WithLabelValues("apply", "conflict_error").Inc()
			return fmt.Errorf("failed to resolve conflicts: %w", err)
		}

		metrics.CollabDeltaOperations.WithLabelValues("apply", "conflict_resolved").Inc()
	}

	// 步骤3: 序列化 Delta 为 JSON
	deltaJSON, err := json.Marshal(resolvedDelta)
	if err != nil {
		metrics.CollabDeltaOperations.WithLabelValues("apply", "error").Inc()
		return fmt.Errorf("failed to serialize delta: %w", err)
	}

	// 步骤3: 应用 Delta 到实际的 USD Layer 文件
	userLayer, exists := session.UserLayers[userID]
	if !exists {
		metrics.CollabDeltaOperations.WithLabelValues("apply", "error").Inc()
		return fmt.Errorf("user layer not found for user: %s", userID)
	}

	ctx := context.Background()

	// 真正应用 Delta 到 USD 文件（阶段2）
	if err := e.applyDeltaToUSDLayer(ctx, userLayer, delta); err != nil {
		e.logger.Error("failed to apply delta to USD layer",
			zap.String("user_layer", userLayer),
			zap.Error(err),
		)
		metrics.CollabDeltaOperations.WithLabelValues("apply", "error").Inc()
		return fmt.Errorf("failed to apply delta to USD layer: %w", err)
	}

	// 步骤4: 存储 Delta JSON 作为历史记录
	// 构建 Delta 存储路径: sessions/{sessionID}/user_{userID}.deltas/{timestamp}.json
	deltaPath := fmt.Sprintf("%s.deltas/%d.json", userLayer, time.Now().UnixNano())
	_, err = e.storage.UploadFile(ctx, deltaPath, bytes.NewReader(deltaJSON), int64(len(deltaJSON)), "application/json")
	if err != nil {
		e.logger.Error("failed to store delta JSON",
			zap.String("delta_path", deltaPath),
			zap.Error(err),
		)
		// 不返回错误，因为 Delta 已经应用成功，只是历史记录失败
	}

	// 步骤5: 更新 Session 状态 - 记录最后一次 Delta
	session.LastDelta = delta
	session.LastDeltaTime = time.Now()

	// 步骤6: 更新属性状态（用于冲突检测）
	if err := e.conflictDetector.UpdateAttributeStates(sessionID, resolvedDelta); err != nil {
		e.logger.Error("failed to update attribute states",
			zap.String("session_id", sessionID),
			zap.Error(err),
		)
		// 不返回错误，因为 Delta 已经应用成功
	}

	// 步骤7: 广播给其他用户
	e.broadcastDelta(session, userID, resolvedDelta)

	duration := time.Since(startTime)
	e.logger.Info("delta applied successfully",
		zap.String("session_id", sessionID),
		zap.String("user_id", userID),
		zap.String("delta_path", deltaPath),
		zap.Int("original_changes", len(delta.Changes)),
		zap.Int("applied_changes", len(resolvedDelta.Changes)),
		zap.Int("conflicts_resolved", len(conflicts)),
		zap.Duration("duration", duration),
	)
	metrics.CollabDeltaOperations.WithLabelValues("apply", "success").Inc()

	return nil
}

// broadcastDelta 广播 Delta 给其他用户（使用 Redis Pub/Sub + WebSocket）
func (e *Engine) broadcastDelta(session *Session, authorID string, delta *usd.Delta) {
	ctx := context.Background()
	channel := fmt.Sprintf("session:%s:deltas", session.ID)

	// 序列化 Delta
	deltaJSON, err := json.Marshal(delta)
	if err != nil {
		e.logger.Error("failed to marshal delta for broadcast",
			zap.String("session_id", session.ID),
			zap.Error(err),
		)
		return
	}

	// 方式1: 发布到 Redis Pub/Sub（跨实例同步）
	subscriberCount, err := e.redis.Client().Publish(ctx, channel, deltaJSON).Result()
	if err != nil {
		e.logger.Error("failed to publish delta to Redis",
			zap.String("channel", channel),
			zap.Error(err),
		)
	}

	e.logger.Info("delta broadcast via Redis Pub/Sub",
		zap.String("session_id", session.ID),
		zap.String("channel", channel),
		zap.String("author", authorID),
		zap.Int64("redis_subscribers", subscriberCount),
		zap.Int("changes", len(delta.Changes)),
	)

	// 方式2: 通过 WebSocket 推送（本实例的实时连接）
	if e.wsHub != nil {
		e.wsHub.BroadcastDelta(session.ID, authorID, delta)
		e.logger.Info("delta broadcast via WebSocket",
			zap.String("session_id", session.ID),
			zap.String("author", authorID),
		)
	}
}

// startSessionSubscription 启动会话的 Redis Pub/Sub 订阅
func (e *Engine) startSessionSubscription(sessionID string) {
	channel := fmt.Sprintf("session:%s:deltas", sessionID)

	// 创建可取消的 context
	ctx, cancel := context.WithCancel(context.Background())

	// 保存 cancel 函数，用于后续清理
	e.subscriptionsMux.Lock()
	e.subscriptions[sessionID] = cancel
	e.subscriptionsMux.Unlock()

	// 启动订阅 goroutine
	go func() {
		pubsub := e.redis.Client().Subscribe(ctx, channel)
		defer func() {
			if err := pubsub.Close(); err != nil {
				e.logger.Error("failed to close redis subscription")
			}
		}()

		e.logger.Info("started Redis Pub/Sub subscription",
			zap.String("session_id", sessionID),
			zap.String("channel", channel),
		)

		// 接收消息
		ch := pubsub.Channel()
		for {
			select {
			case <-ctx.Done():
				e.logger.Info("stopped Redis Pub/Sub subscription",
					zap.String("session_id", sessionID),
				)
				return
			case msg := <-ch:
				if msg == nil {
					continue
				}

				// 解析 Delta
				var delta usd.Delta
				if err := json.Unmarshal([]byte(msg.Payload), &delta); err != nil {
					e.logger.Error("failed to unmarshal delta from Pub/Sub",
						zap.String("session_id", sessionID),
						zap.Error(err),
					)
					continue
				}

				// 处理接收到的 Delta
				e.handleReceivedDelta(sessionID, &delta)
			}
		}
	}()
}

// handleReceivedDelta 处理从 Redis Pub/Sub 接收到的 Delta
func (e *Engine) handleReceivedDelta(sessionID string, delta *usd.Delta) {
	e.logger.Info("received delta from Redis Pub/Sub",
		zap.String("session_id", sessionID),
		zap.String("author", delta.Author),
		zap.Int("changes", len(delta.Changes)),
	)

	// 阶段1: 暂时只记录日志
	// 阶段2: 可以在这里实现：
	// - 推送到 WebSocket 连接
	// - 触发回调函数
	// - 更新本地缓存等

	// 示例：遍历会话的所有参与者（除作者外）
	session, err := e.GetSession(sessionID)
	if err != nil {
		return
	}

	for uid := range session.Participants {
		if uid != delta.Author {
			e.logger.Debug("delta ready for user",
				zap.String("session_id", sessionID),
				zap.String("user_id", uid),
				zap.String("author", delta.Author),
			)
			// TODO: 这里可以推送给具体用户
			// 例如: websocketManager.Send(uid, delta)
		}
	}
}

// CloseSession 关闭会话并清理资源
func (e *Engine) CloseSession(sessionID string) error {
	// 取消 Redis 订阅
	e.subscriptionsMux.Lock()
	if cancel, exists := e.subscriptions[sessionID]; exists {
		cancel()
		delete(e.subscriptions, sessionID)
	}
	e.subscriptionsMux.Unlock()

	// 清理属性状态（用于冲突检测）
	if err := e.conflictDetector.ClearSessionStates(sessionID); err != nil {
		e.logger.Error("failed to clear session states",
			zap.String("session_id", sessionID),
			zap.Error(err),
		)
		// 继续执行，不返回错误
	}

	// 删除会话
	e.sessionsMux.Lock()
	delete(e.sessions, sessionID)
	e.sessionsMux.Unlock()

	e.logger.Info("session closed",
		zap.String("session_id", sessionID),
	)

	metrics.CollabSessions.Dec()

	return nil
}

// createUserLayer 为用户创建初始 USD Layer 文件
func (e *Engine) createUserLayer(ctx context.Context, userLayer string, userID string) error {
	// 创建临时目录
	tempDir, err := os.MkdirTemp("", "usd-layer-*")
	if err != nil {
		return fmt.Errorf("failed to create temp directory: %w", err)
	}
	defer func() {
		if err := os.RemoveAll(tempDir); err != nil {
			e.logger.Error("failed to remove temp directory")
		}
	}()

	// 生成临时文件路径
	tempLayerPath := filepath.Join(tempDir, filepath.Base(userLayer))

	// 使用 USD Executor 创建 Layer
	if err := e.usdExecutor.CreateLayer(ctx, tempLayerPath, "", userID); err != nil {
		return fmt.Errorf("failed to create USD layer: %w", err)
	}

	// 上传 Layer 文件到 MinIO
	layerFile, err := os.Open(tempLayerPath)
	if err != nil {
		return fmt.Errorf("failed to open layer file: %w", err)
	}
	defer func() {
		if err := layerFile.Close(); err != nil {
			e.logger.Error("failed to close layer file")
		}
	}()

	stat, err := layerFile.Stat()
	if err != nil {
		return fmt.Errorf("failed to stat layer file: %w", err)
	}

	_, err = e.storage.UploadFile(ctx, userLayer, layerFile, stat.Size(), "application/x-usd")
	if err != nil {
		return fmt.Errorf("failed to upload layer to MinIO: %w", err)
	}

	e.logger.Info("created user USD layer",
		zap.String("user_id", userID),
		zap.String("layer_path", userLayer),
		zap.Int64("size", stat.Size()),
	)

	return nil
}

// applyDeltaToUSDLayer 应用 Delta 到 USD Layer 文件
func (e *Engine) applyDeltaToUSDLayer(ctx context.Context, userLayer string, delta *usd.Delta) error {
	// 创建临时目录
	tempDir, err := os.MkdirTemp("", "usd-delta-*")
	if err != nil {
		return fmt.Errorf("failed to create temp directory: %w", err)
	}
	defer func() {
		if err := os.RemoveAll(tempDir); err != nil {
			e.logger.Error("failed to remove temp directory")
		}
	}()

	// 下载当前 Layer
	tempLayerPath := filepath.Join(tempDir, filepath.Base(userLayer))
	object, err := e.storage.DownloadFile(ctx, userLayer, "")
	if err != nil {
		return fmt.Errorf("failed to download layer: %w", err)
	}
	defer func() {
		if err := object.Close(); err != nil {
			e.logger.Error("failed to close object")
		}
	}()

	// 写入临时文件
	tempFile, err := os.Create(tempLayerPath)
	if err != nil {
		return fmt.Errorf("failed to create temp file: %w", err)
	}

	_, err = tempFile.ReadFrom(object)
	defer func() {
		if err := tempFile.Close(); err != nil {
			e.logger.Error("failed to close temp file")
		}
	}()
	if err != nil {
		return fmt.Errorf("failed to write temp file: %w", err)
	}

	// 使用 USD Executor 应用 Delta
	if err := e.usdExecutor.ApplyDelta(ctx, tempLayerPath, delta); err != nil {
		return fmt.Errorf("failed to apply delta: %w", err)
	}

	e.logger.Info("delta applied to USD layer",
		zap.String("layer_path", userLayer),
		zap.Int("change_count", len(delta.Changes)),
	)

	// 上传更新后的 Layer
	layerFile, err := os.Open(tempLayerPath)
	if err != nil {
		return fmt.Errorf("failed to open updated layer: %w", err)
	}
	defer func() {
		if err := layerFile.Close(); err != nil {
			e.logger.Error("failed to close updated layer")
		}
	}()

	stat, err := layerFile.Stat()
	if err != nil {
		return fmt.Errorf("failed to stat layer file: %w", err)
	}

	_, err = e.storage.UploadFile(ctx, userLayer, layerFile, stat.Size(), "application/x-usd")
	if err != nil {
		return fmt.Errorf("failed to upload updated layer: %w", err)
	}

	e.logger.Info("uploaded updated USD layer",
		zap.String("layer_path", userLayer),
		zap.Int64("size", stat.Size()),
	)

	return nil
}

// ListDeltas 列出用户的 Delta 历史
func (e *Engine) ListDeltas(sessionID, userID string, limit int) ([]*usd.Delta, error) {
	session, err := e.GetSession(sessionID)
	if err != nil {
		return nil, fmt.Errorf("session not found: %w", err)
	}

	userLayer, exists := session.UserLayers[userID]
	if !exists {
		return nil, fmt.Errorf("user layer not found for user: %s", userID)
	}

	ctx := context.Background()
	deltaPrefix := fmt.Sprintf("%s.deltas/", userLayer)

	// 列出所有 Delta JSON 文件
	objects, err := e.storage.ListObjects(ctx, deltaPrefix, true)
	if err != nil {
		return nil, fmt.Errorf("failed to list delta files: %w", err)
	}

	// 收集所有 Delta 文件，按时间戳排序
	type deltaFile struct {
		path      string
		timestamp int64
	}
	var files []deltaFile

	for _, object := range objects {
		// 从文件名提取时间戳：{timestamp}.json
		name := filepath.Base(object.Key)
		if !strings.HasSuffix(name, ".json") {
			continue
		}

		timestampStr := strings.TrimSuffix(name, ".json")
		timestamp, err := strconv.ParseInt(timestampStr, 10, 64)
		if err != nil {
			continue
		}

		files = append(files, deltaFile{
			path:      object.Key,
			timestamp: timestamp,
		})
	}

	// 按时间戳降序排序（最新的在前）
	sort.Slice(files, func(i, j int) bool {
		return files[i].timestamp > files[j].timestamp
	})

	// 限制数量
	if limit > 0 && len(files) > limit {
		files = files[:limit]
	}

	// 读取 Delta JSON
	deltas := make([]*usd.Delta, 0, len(files))
	for _, file := range files {
		func() { // 匿名函数隔离作用域
			object, err := e.storage.DownloadFile(ctx, file.path, "")
			if err != nil {
				e.logger.Error("failed to download delta file",
					zap.String("path", file.path),
					zap.Error(err))
				return
			}
			defer func() {
				if err := object.Close(); err != nil {
					e.logger.Warn("failed to close storage object",
						zap.String("path", file.path),
						zap.Error(err))
				}
			}()

			data, err := io.ReadAll(object)
			if err != nil {
				e.logger.Error("failed to read delta file",
					zap.String("path", file.path),
					zap.Error(err))
				return
			}

			var delta usd.Delta
			if err := json.Unmarshal(data, &delta); err != nil {
				e.logger.Error("failed to unmarshal delta",
					zap.String("path", file.path),
					zap.Error(err))
				return
			}

			deltas = append(deltas, &delta)
		}()
	}

	e.logger.Info("listed delta history",
		zap.String("session_id", sessionID),
		zap.String("user_id", userID),
		zap.Int("count", len(deltas)),
	)

	return deltas, nil
}

// GetDeltaAt 获取特定时间点的 Delta
func (e *Engine) GetDeltaAt(sessionID, userID string, timestamp time.Time) (*usd.Delta, error) {
	session, err := e.GetSession(sessionID)
	if err != nil {
		return nil, fmt.Errorf("session not found: %w", err)
	}

	userLayer, exists := session.UserLayers[userID]
	if !exists {
		return nil, fmt.Errorf("user layer not found for user: %s", userID)
	}

	ctx := context.Background()

	// 构建 Delta 文件路径
	deltaPath := fmt.Sprintf("%s.deltas/%d.json", userLayer, timestamp.UnixNano())

	// 下载 Delta JSON
	object, err := e.storage.DownloadFile(ctx, deltaPath, "")
	if err != nil {
		return nil, fmt.Errorf("delta not found at timestamp: %w", err)
	}
	defer func() {
		if err := object.Close(); err != nil {
			e.logger.Warn("failed to close storage object")
		}
	}()

	data, err := io.ReadAll(object)
	if err != nil {
		return nil, fmt.Errorf("failed to read delta: %w", err)
	}

	var delta usd.Delta
	if err := json.Unmarshal(data, &delta); err != nil {
		return nil, fmt.Errorf("failed to unmarshal delta: %w", err)
	}

	return &delta, nil
}

// GetLayerHistory 获取 Layer 的完整修改历史
func (e *Engine) GetLayerHistory(sessionID, userID string, startTime, endTime time.Time) ([]*usd.Delta, error) {
	allDeltas, err := e.ListDeltas(sessionID, userID, 0) // 获取所有
	if err != nil {
		return nil, err
	}

	// 过滤时间范围
	var filteredDeltas []*usd.Delta
	for _, delta := range allDeltas {
		if (delta.Timestamp.After(startTime) || delta.Timestamp.Equal(startTime)) &&
			(delta.Timestamp.Before(endTime) || delta.Timestamp.Equal(endTime)) {
			filteredDeltas = append(filteredDeltas, delta)
		}
	}

	e.logger.Info("retrieved layer history",
		zap.String("session_id", sessionID),
		zap.String("user_id", userID),
		zap.Time("start_time", startTime),
		zap.Time("end_time", endTime),
		zap.Int("count", len(filteredDeltas)),
	)

	return filteredDeltas, nil
}

// Session 协同会话
type Session struct {
	ID            string
	StageURL      string
	BaseLayers    []string
	UserLayers    map[string]string
	Participants  map[string]*User
	LockManager   *LockManager
	CreatedAt     time.Time
	LastDelta     *usd.Delta // 最后应用的 Delta
	LastDeltaTime time.Time  // 最后 Delta 时间
}

// User 用户
type User struct {
	ID       string
	JoinedAt time.Time
}

// Undo 撤销最后一个 Delta
func (e *Engine) Undo(sessionID, userID string) error {
	e.logger.Info("undoing last delta",
		zap.String("session_id", sessionID),
		zap.String("user_id", userID),
	)

	// 获取用户的 Delta 历史
	deltas, err := e.ListDeltas(sessionID, userID, 1) // 只获取最后一个
	if err != nil {
		return fmt.Errorf("failed to get delta history: %w", err)
	}

	if len(deltas) == 0 {
		return fmt.Errorf("no deltas to undo")
	}

	lastDelta := deltas[0]

	// 获取前一个状态（用于生成反向 Delta）
	previousState := make(map[string]map[string]interface{})

	// 简化版：生成基本的反向操作
	// 在生产环境中，应该从历史中读取准确的前一状态
	for _, change := range lastDelta.Changes {
		if change.Operation == "Modify" {
			// 对于 Modify，我们需要之前的值
			// 这里简化处理，实际应该从更早的 Delta 或 USD 文件中获取
			previousState[change.PrimPath] = make(map[string]interface{})
		} else if change.Operation == "Delete" {
			// 对于 Delete，需要恢复的数据
			previousState[change.PrimPath] = change.Attributes
		}
	}

	// 生成反向 Delta
	reverseDelta := usd.GenerateReverseDelta(lastDelta, previousState)

	// 应用反向 Delta
	if err := e.ApplyDelta(sessionID, userID, reverseDelta); err != nil {
		metrics.CollabDeltaOperations.WithLabelValues("undo", "error").Inc()
		return fmt.Errorf("failed to apply reverse delta: %w", err)
	}

	// 删除原始 Delta（从历史中移除）
	ctx := context.Background()
	session, _ := e.GetSession(sessionID)
	userLayer := session.UserLayers[userID]
	deltaPath := fmt.Sprintf("%s.deltas/%d.json", userLayer, lastDelta.Timestamp.UnixNano())

	if err := e.storage.DeleteFile(ctx, deltaPath); err != nil {
		e.logger.Error("failed to delete original delta",
			zap.String("delta_path", deltaPath),
			zap.Error(err),
		)
		// 不返回错误，因为 undo 已经成功
	}

	e.logger.Info("undo completed",
		zap.String("session_id", sessionID),
		zap.String("user_id", userID),
		zap.Time("undone_timestamp", lastDelta.Timestamp),
	)
	metrics.CollabDeltaOperations.WithLabelValues("undo", "success").Inc()

	return nil
}

// UndoToTimestamp 撤销到特定时间点
func (e *Engine) UndoToTimestamp(sessionID, userID string, targetTime time.Time) error {
	e.logger.Info("undoing to timestamp",
		zap.String("session_id", sessionID),
		zap.String("user_id", userID),
		zap.Time("target_time", targetTime),
	)

	// 获取所有需要撤销的 Delta（在 targetTime 之后的）
	deltas, err := e.ListDeltas(sessionID, userID, 0)
	if err != nil {
		return fmt.Errorf("failed to get delta history: %w", err)
	}

	undoCount := 0
	for _, delta := range deltas {
		if delta.Timestamp.After(targetTime) {
			if err := e.Undo(sessionID, userID); err != nil {
				return fmt.Errorf("failed to undo delta at %v: %w", delta.Timestamp, err)
			}
			undoCount++
		}
	}

	e.logger.Info("undo to timestamp completed",
		zap.String("session_id", sessionID),
		zap.String("user_id", userID),
		zap.Time("target_time", targetTime),
		zap.Int("undone_count", undoCount),
	)

	return nil
}

// ReplayDelta 重新应用 Delta（用于 Redo）
func (e *Engine) ReplayDelta(sessionID, userID string, delta *usd.Delta) error {
	e.logger.Info("replaying delta",
		zap.String("session_id", sessionID),
		zap.String("user_id", userID),
		zap.Time("original_timestamp", delta.Timestamp),
	)

	// 重新应用 Delta
	if err := e.ApplyDelta(sessionID, userID, delta); err != nil {
		metrics.CollabDeltaOperations.WithLabelValues("redo", "error").Inc()
		return fmt.Errorf("failed to replay delta: %w", err)
	}

	e.logger.Info("delta replayed",
		zap.String("session_id", sessionID),
		zap.String("user_id", userID),
	)
	metrics.CollabDeltaOperations.WithLabelValues("redo", "success").Inc()

	return nil
}
