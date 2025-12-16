package usd

import "errors"

var (
	// ErrInvalidPrimPath Prim 路径格式无效
	ErrInvalidPrimPath = errors.New("invalid prim path: must start with /")

	// ErrLayerNotFound Layer 文件不存在
	ErrLayerNotFound = errors.New("USD layer file not found")

	// ErrDependencyNotFound 依赖文件不存在
	ErrDependencyNotFound = errors.New("USD dependency not found")

	// ErrDeltaApplyFailed Delta 应用失败
	ErrDeltaApplyFailed = errors.New("failed to apply delta to USD layer")

	// ErrPythonScriptFailed Python 脚本执行失败
	ErrPythonScriptFailed = errors.New("USD python script execution failed")

	// ErrInvalidDelta Delta 格式无效
	ErrInvalidDelta = errors.New("invalid USD delta format")

	// ErrLayerCreateFailed Layer 创建失败
	ErrLayerCreateFailed = errors.New("failed to create USD layer")

	// ErrInvalidOperation 无效的操作类型
	ErrInvalidOperation = errors.New("invalid operation type: must be Add, Modify, or Delete")
)
