package usd

import "time"

// Delta USD 文件的增量变更
type Delta struct {
	LayerPath string       `json:"layer_path"`
	Changes   []PrimChange `json:"changes"`
	Timestamp time.Time    `json:"timestamp"`
	Author    string       `json:"author"`
}

// PrimChange Prim 的变更操作
type PrimChange struct {
	PrimPath   string                 `json:"prim_path"`
	Operation  string                 `json:"operation"` // Add, Modify, Delete
	Attributes map[string]interface{} `json:"attributes"`
}

// LayerInfo USD Layer 的信息
type LayerInfo struct {
	LayerPath string   `json:"layer_path"`
	PrimCount int      `json:"prim_count"`
	PrimPaths []string `json:"prim_paths"`
	Sublayer  []string `json:"sublayer"`
	Author    string   `json:"author"`
}

// Dependency USD 文件依赖
type Dependency struct {
	Type string `json:"type"` // Reference, Payload, Sublayer
	Path string `json:"path"`
}

// UndoOperation Undo 操作记录
type UndoOperation struct {
	DeltaTimestamp int64  // 要撤销的 Delta 时间戳
	ReverseDelta   *Delta // 反向 Delta
}

// OperationType Prim 操作类型常量
const (
	OperationAdd    = "Add"
	OperationModify = "Modify"
	OperationDelete = "Delete"
)
