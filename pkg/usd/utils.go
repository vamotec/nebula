package usd

import (
	"strings"
	"time"
)

// ValidatePrimPath 验证 Prim 路径格式
func ValidatePrimPath(path string) error {
	if !strings.HasPrefix(path, "/") {
		return ErrInvalidPrimPath
	}
	// 可以添加更多验证规则，如检查非法字符等
	return nil
}

// ValidateOperation 验证操作类型
func ValidateOperation(operation string) error {
	switch operation {
	case OperationAdd, OperationModify, OperationDelete:
		return nil
	default:
		return ErrInvalidOperation
	}
}

// MergePrimChanges 合并多个 PrimChange，解决冲突
// 策略：后面的修改覆盖前面的修改
func MergePrimChanges(changes []PrimChange) []PrimChange {
	// 使用 map 去重，key 是 PrimPath
	changeMap := make(map[string]PrimChange)

	for _, change := range changes {
		// 如果是 Delete 操作，直接覆盖之前的所有操作
		if change.Operation == OperationDelete {
			changeMap[change.PrimPath] = change
			continue
		}

		// 如果已存在该 Prim 的修改
		if existing, exists := changeMap[change.PrimPath]; exists {
			// 如果之前是 Delete，新操作是 Add，则保留 Add
			if existing.Operation == OperationDelete && change.Operation == OperationAdd {
				changeMap[change.PrimPath] = change
				continue
			}

			// 如果都是 Modify，合并属性
			if existing.Operation == OperationModify && change.Operation == OperationModify {
				// 合并属性：后面的覆盖前面的
				for k, v := range change.Attributes {
					existing.Attributes[k] = v
				}
				changeMap[change.PrimPath] = existing
				continue
			}
		}

		// 默认情况：直接设置或覆盖
		changeMap[change.PrimPath] = change
	}

	// 转换回 slice
	merged := make([]PrimChange, 0, len(changeMap))
	for _, change := range changeMap {
		merged = append(merged, change)
	}

	return merged
}

// GenerateReverseDelta 生成反向 Delta（用于 Undo）
func GenerateReverseDelta(original *Delta, previousState map[string]map[string]interface{}) *Delta {
	reverseDelta := &Delta{
		LayerPath: original.LayerPath,
		Timestamp: time.Now(),
		Author:    original.Author,
		Changes:   []PrimChange{},
	}

	for _, change := range original.Changes {
		switch change.Operation {
		case OperationAdd:
			// Add 的反向操作是 Delete
			reverseDelta.Changes = append(reverseDelta.Changes, PrimChange{
				PrimPath:   change.PrimPath,
				Operation:  OperationDelete,
				Attributes: map[string]interface{}{},
			})

		case OperationModify:
			// Modify 的反向操作是恢复之前的值
			if prevAttrs, exists := previousState[change.PrimPath]; exists {
				reverseDelta.Changes = append(reverseDelta.Changes, PrimChange{
					PrimPath:   change.PrimPath,
					Operation:  OperationModify,
					Attributes: prevAttrs,
				})
			}

		case OperationDelete:
			// Delete 的反向操作是 Add（恢复之前的状态）
			if prevAttrs, exists := previousState[change.PrimPath]; exists {
				reverseDelta.Changes = append(reverseDelta.Changes, PrimChange{
					PrimPath:   change.PrimPath,
					Operation:  OperationAdd,
					Attributes: prevAttrs,
				})
			}
		}
	}

	return reverseDelta
}

// CloneDelta 深拷贝 Delta
func CloneDelta(delta *Delta) *Delta {
	if delta == nil {
		return nil
	}

	cloned := &Delta{
		LayerPath: delta.LayerPath,
		Timestamp: delta.Timestamp,
		Author:    delta.Author,
		Changes:   make([]PrimChange, len(delta.Changes)),
	}

	for i, change := range delta.Changes {
		cloned.Changes[i] = PrimChange{
			PrimPath:   change.PrimPath,
			Operation:  change.Operation,
			Attributes: make(map[string]interface{}),
		}
		// 深拷贝属性
		for k, v := range change.Attributes {
			cloned.Changes[i].Attributes[k] = v
		}
	}

	return cloned
}

// FilterChangesByPrimPath 根据 Prim 路径前缀过滤变更
func FilterChangesByPrimPath(changes []PrimChange, pathPrefix string) []PrimChange {
	filtered := make([]PrimChange, 0)
	for _, change := range changes {
		if strings.HasPrefix(change.PrimPath, pathPrefix) {
			filtered = append(filtered, change)
		}
	}
	return filtered
}
