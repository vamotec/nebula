package collab

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/vamotec/nebula/pkg/storage"
	"github.com/vamotec/nebula/pkg/usd"
	"go.uber.org/zap"
)

// ConflictDetector 冲突检测器
type ConflictDetector struct {
	redis  *storage.RedisClient
	logger *zap.Logger
}

// NewConflictDetector 创建冲突检测器
func NewConflictDetector(redis *storage.RedisClient, logger *zap.Logger) *ConflictDetector {
	return &ConflictDetector{
		redis:  redis,
		logger: logger,
	}
}

// AttributeState 属性状态（用于冲突检测）
type AttributeState struct {
	PrimPath      string      `json:"prim_path"`
	AttributeName string      `json:"attribute_name"`
	Value         interface{} `json:"value"`
	LastModified  time.Time   `json:"last_modified"`
	LastAuthor    string      `json:"last_author"`
	Version       int64       `json:"version"`
}

// ConflictInfo 冲突信息
type ConflictInfo struct {
	PrimPath      string      `json:"prim_path"`
	AttributeName string      `json:"attribute_name"`
	CurrentValue  interface{} `json:"current_value"`
	CurrentAuthor string      `json:"current_author"`
	NewValue      interface{} `json:"new_value"`
	NewAuthor     string      `json:"new_author"`
	ConflictType  string      `json:"conflict_type"` // "concurrent_modify", "version_mismatch"
}

// ConflictResolution 冲突解决记录
type ConflictResolution struct {
	SessionID     string         `json:"session_id"`
	Timestamp     time.Time      `json:"timestamp"`
	Strategy      MergeStrategy  `json:"strategy"`
	Conflicts     []ConflictInfo `json:"conflicts"`
	ResolvedBy    string         `json:"resolved_by"` // 解决者（通常是 delta author）
	SkippedCount  int            `json:"skipped_count"`
	AppliedCount  int            `json:"applied_count"`
}

// MergeStrategy 合并策略
type MergeStrategy string

const (
	// MergeStrategyLastWriteWins 最后写入获胜
	MergeStrategyLastWriteWins MergeStrategy = "last_write_wins"
	// MergeStrategyAttributeLevel 属性级别合并（推荐）
	MergeStrategyAttributeLevel MergeStrategy = "attribute_level"
	// MergeStrategyManual 需要手动解决
	MergeStrategyManual MergeStrategy = "manual"
)

// DetectConflicts 检测 Delta 应用时的冲突
func (cd *ConflictDetector) DetectConflicts(sessionID string, delta *usd.Delta) ([]ConflictInfo, error) {
	ctx := context.Background()
	var conflicts []ConflictInfo

	// 遍历 Delta 中的每个变更
	for _, change := range delta.Changes {
		// 只检查 Modify 操作的冲突
		if change.Operation != "Modify" {
			continue
		}

		// 检查每个属性
		for attrName, newValue := range change.Attributes {
			// 获取当前属性状态
			stateKey := fmt.Sprintf("attr:session:%s:prim:%s:attr:%s", sessionID, change.PrimPath, attrName)
			stateJSON, err := cd.redis.Client().Get(ctx, stateKey).Result()

			if err != nil {
				// 属性不存在，没有冲突
				continue
			}

			var currentState AttributeState
			if err := json.Unmarshal([]byte(stateJSON), &currentState); err != nil {
				cd.logger.Error("failed to unmarshal attribute state",
					zap.String("state_key", stateKey),
					zap.Error(err),
				)
				continue
			}

			// 检查是否是同一作者
			if currentState.LastAuthor == delta.Author {
				// 同一作者，没有冲突
				continue
			}

			// 检查时间差（如果在很短时间内修改，认为是并发冲突）
			timeDiff := delta.Timestamp.Sub(currentState.LastModified)
			if timeDiff < 5*time.Second && timeDiff > -5*time.Second {
				conflicts = append(conflicts, ConflictInfo{
					PrimPath:      change.PrimPath,
					AttributeName: attrName,
					CurrentValue:  currentState.Value,
					CurrentAuthor: currentState.LastAuthor,
					NewValue:      newValue,
					NewAuthor:     delta.Author,
					ConflictType:  "concurrent_modify",
				})

				cd.logger.Warn("concurrent modification detected",
					zap.String("prim_path", change.PrimPath),
					zap.String("attribute", attrName),
					zap.String("current_author", currentState.LastAuthor),
					zap.String("new_author", delta.Author),
				)
			}
		}
	}

	return conflicts, nil
}

// ResolveConflicts 解决冲突
func (cd *ConflictDetector) ResolveConflicts(sessionID string, delta *usd.Delta, conflicts []ConflictInfo, strategy MergeStrategy) (*usd.Delta, error) {
	var resolvedDelta *usd.Delta
	var skippedCount int
	var appliedCount int

	switch strategy {
	case MergeStrategyLastWriteWins:
		// 最后写入获胜，直接使用新 Delta
		resolvedDelta = delta
		appliedCount = len(delta.Changes)
		skippedCount = 0

		cd.logger.Info("conflicts resolved using last-write-wins",
			zap.String("session_id", sessionID),
			zap.Int("conflicts", len(conflicts)),
		)

	case MergeStrategyAttributeLevel:
		// 属性级别合并：只合并没有冲突的属性
		resolvedDelta = &usd.Delta{
			LayerPath: delta.LayerPath,
			Timestamp: delta.Timestamp,
			Author:    delta.Author,
			Changes:   []usd.PrimChange{},
		}

		// 创建冲突映射
		conflictMap := make(map[string]map[string]bool) // prim_path -> attr_name -> true
		for _, conflict := range conflicts {
			if conflictMap[conflict.PrimPath] == nil {
				conflictMap[conflict.PrimPath] = make(map[string]bool)
			}
			conflictMap[conflict.PrimPath][conflict.AttributeName] = true
		}

		// 过滤掉冲突的属性
		for _, change := range delta.Changes {
			if change.Operation != "Modify" {
				// 非 Modify 操作，保留
				resolvedDelta.Changes = append(resolvedDelta.Changes, change)
				appliedCount++
				continue
			}

			// 过滤属性
			filteredAttrs := make(map[string]interface{})
			originalAttrCount := len(change.Attributes)
			for attrName, attrValue := range change.Attributes {
				if conflictMap[change.PrimPath] != nil && conflictMap[change.PrimPath][attrName] {
					// 跳过冲突的属性
					cd.logger.Info("skipping conflicting attribute",
						zap.String("session_id", sessionID),
						zap.String("prim_path", change.PrimPath),
						zap.String("attribute", attrName),
					)
					skippedCount++
					continue
				}
				filteredAttrs[attrName] = attrValue
			}

			// 如果还有属性，添加到结果
			if len(filteredAttrs) > 0 {
				resolvedDelta.Changes = append(resolvedDelta.Changes, usd.PrimChange{
					PrimPath:   change.PrimPath,
					Operation:  change.Operation,
					Attributes: filteredAttrs,
				})
				appliedCount += len(filteredAttrs)
			}

			// 统计跳过的属性
			if originalAttrCount > len(filteredAttrs) {
				cd.logger.Warn("some attributes skipped due to conflicts",
					zap.String("session_id", sessionID),
					zap.String("prim_path", change.PrimPath),
					zap.Int("original", originalAttrCount),
					zap.Int("applied", len(filteredAttrs)),
				)
			}
		}

		cd.logger.Info("conflicts resolved using attribute-level merge",
			zap.String("session_id", sessionID),
			zap.Int("original_changes", len(delta.Changes)),
			zap.Int("resolved_changes", len(resolvedDelta.Changes)),
			zap.Int("conflicts", len(conflicts)),
			zap.Int("skipped", skippedCount),
			zap.Int("applied", appliedCount),
		)

	case MergeStrategyManual:
		// 需要手动解决，记录到历史但不应用
		cd.logger.Warn("manual conflict resolution required",
			zap.String("session_id", sessionID),
			zap.Int("conflicts", len(conflicts)),
		)

		// 记录到历史
		if err := cd.recordConflictResolution(sessionID, delta, conflicts, strategy, 0, 0); err != nil {
			cd.logger.Error("failed to record conflict resolution",
				zap.String("session_id", sessionID),
				zap.Error(err),
			)
		}

		return nil, fmt.Errorf("manual conflict resolution required for %d conflicts", len(conflicts))

	default:
		return nil, fmt.Errorf("unknown merge strategy: %s", strategy)
	}

	// 记录冲突解决历史
	if err := cd.recordConflictResolution(sessionID, delta, conflicts, strategy, skippedCount, appliedCount); err != nil {
		cd.logger.Error("failed to record conflict resolution",
			zap.String("session_id", sessionID),
			zap.Error(err),
		)
		// 不影响主流程，继续执行
	}

	return resolvedDelta, nil
}

// UpdateAttributeStates 更新属性状态（在 Delta 成功应用后调用）
func (cd *ConflictDetector) UpdateAttributeStates(sessionID string, delta *usd.Delta) error {
	ctx := context.Background()

	for _, change := range delta.Changes {
		for attrName, attrValue := range change.Attributes {
			state := AttributeState{
				PrimPath:      change.PrimPath,
				AttributeName: attrName,
				Value:         attrValue,
				LastModified:  delta.Timestamp,
				LastAuthor:    delta.Author,
				Version:       time.Now().UnixNano(),
			}

			stateJSON, err := json.Marshal(state)
			if err != nil {
				return fmt.Errorf("failed to marshal attribute state: %w", err)
			}

			// 存储到 Redis，设置 24 小时过期（会话一般不会超过这个时间）
			stateKey := fmt.Sprintf("attr:session:%s:prim:%s:attr:%s", sessionID, change.PrimPath, attrName)
			if err := cd.redis.Client().Set(ctx, stateKey, stateJSON, 24*time.Hour).Err(); err != nil {
				return fmt.Errorf("failed to store attribute state: %w", err)
			}
		}
	}

	cd.logger.Debug("updated attribute states",
		zap.String("session_id", sessionID),
		zap.String("author", delta.Author),
		zap.Int("changes", len(delta.Changes)),
	)

	return nil
}

// recordConflictResolution 记录冲突解决历史到 Redis
func (cd *ConflictDetector) recordConflictResolution(sessionID string, delta *usd.Delta, conflicts []ConflictInfo, strategy MergeStrategy, skippedCount, appliedCount int) error {
	ctx := context.Background()

	resolution := ConflictResolution{
		SessionID:    sessionID,
		Timestamp:    time.Now(),
		Strategy:     strategy,
		Conflicts:    conflicts,
		ResolvedBy:   delta.Author,
		SkippedCount: skippedCount,
		AppliedCount: appliedCount,
	}

	resolutionJSON, err := json.Marshal(resolution)
	if err != nil {
		return fmt.Errorf("failed to marshal conflict resolution: %w", err)
	}

	// 使用时间戳作为键的一部分，确保唯一性
	key := fmt.Sprintf("conflict:session:%s:resolution:%d", sessionID, time.Now().UnixNano())

	// 存储到 Redis，设置 7 天过期（用于审计）
	if err := cd.redis.Client().Set(ctx, key, resolutionJSON, 7*24*time.Hour).Err(); err != nil {
		return fmt.Errorf("failed to store conflict resolution: %w", err)
	}

	cd.logger.Info("conflict resolution recorded",
		zap.String("session_id", sessionID),
		zap.String("strategy", string(strategy)),
		zap.Int("conflicts", len(conflicts)),
		zap.Int("skipped", skippedCount),
		zap.Int("applied", appliedCount),
	)

	return nil
}

// GetConflictHistory 获取会话的冲突解决历史
func (cd *ConflictDetector) GetConflictHistory(sessionID string, limit int) ([]ConflictResolution, error) {
	ctx := context.Background()

	// 查找所有相关的键
	pattern := fmt.Sprintf("conflict:session:%s:resolution:*", sessionID)
	keys, err := cd.redis.Client().Keys(ctx, pattern).Result()
	if err != nil {
		return nil, fmt.Errorf("failed to query conflict history: %w", err)
	}

	if len(keys) == 0 {
		return []ConflictResolution{}, nil
	}

	// 获取所有记录
	var resolutions []ConflictResolution
	for _, key := range keys {
		resolutionJSON, err := cd.redis.Client().Get(ctx, key).Result()
		if err != nil {
			cd.logger.Warn("failed to get conflict resolution",
				zap.String("key", key),
				zap.Error(err),
			)
			continue
		}

		var resolution ConflictResolution
		if err := json.Unmarshal([]byte(resolutionJSON), &resolution); err != nil {
			cd.logger.Warn("failed to unmarshal conflict resolution",
				zap.String("key", key),
				zap.Error(err),
			)
			continue
		}

		resolutions = append(resolutions, resolution)
	}

	// 按时间排序（最新的在前）
	// 使用简单的冒泡排序
	for i := 0; i < len(resolutions)-1; i++ {
		for j := 0; j < len(resolutions)-i-1; j++ {
			if resolutions[j].Timestamp.Before(resolutions[j+1].Timestamp) {
				resolutions[j], resolutions[j+1] = resolutions[j+1], resolutions[j]
			}
		}
	}

	// 限制返回数量
	if limit > 0 && len(resolutions) > limit {
		resolutions = resolutions[:limit]
	}

	cd.logger.Debug("conflict history retrieved",
		zap.String("session_id", sessionID),
		zap.Int("count", len(resolutions)),
	)

	return resolutions, nil
}

// ClearSessionStates 清理会话的所有属性状态和冲突历史
func (cd *ConflictDetector) ClearSessionStates(sessionID string) error {
	ctx := context.Background()

	totalDeleted := 0

	// 清理属性状态
	attrPattern := fmt.Sprintf("attr:session:%s:*", sessionID)
	attrIter := cd.redis.Client().Scan(ctx, 0, attrPattern, 0).Iterator()

	for attrIter.Next(ctx) {
		key := attrIter.Val()
		if err := cd.redis.Client().Del(ctx, key).Err(); err != nil {
			cd.logger.Error("failed to delete attribute state",
				zap.String("key", key),
				zap.Error(err),
			)
		} else {
			totalDeleted++
		}
	}

	if err := attrIter.Err(); err != nil {
		return fmt.Errorf("failed to scan attribute states: %w", err)
	}

	// 清理冲突历史
	conflictPattern := fmt.Sprintf("conflict:session:%s:*", sessionID)
	conflictIter := cd.redis.Client().Scan(ctx, 0, conflictPattern, 0).Iterator()

	for conflictIter.Next(ctx) {
		key := conflictIter.Val()
		if err := cd.redis.Client().Del(ctx, key).Err(); err != nil {
			cd.logger.Error("failed to delete conflict history",
				zap.String("key", key),
				zap.Error(err),
			)
		} else {
			totalDeleted++
		}
	}

	if err := conflictIter.Err(); err != nil {
		return fmt.Errorf("failed to scan conflict history: %w", err)
	}

	cd.logger.Info("cleared session states and conflict history",
		zap.String("session_id", sessionID),
		zap.Int("total_deleted", totalDeleted),
	)

	return nil
}
