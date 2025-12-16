package usd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"

	"go.uber.org/zap"
)

// Executor USD Python 脚本执行器
type Executor struct {
	scriptPath string
	logger     *zap.Logger
}

// NewExecutor 创建 USD 执行器
func NewExecutor(logger *zap.Logger) *Executor {
	return &Executor{
		scriptPath: filepath.Join("scripts", "usd_diff.py"),
		logger:     logger,
	}
}

// ComputeDiff 计算两个 USD Layer 之间的差异
func (e *Executor) ComputeDiff(ctx context.Context, basePath, modifiedPath string) (*Delta, error) {
	e.logger.Info("computing USD diff",
		zap.String("base", basePath),
		zap.String("modified", modifiedPath),
	)

	cmd := exec.CommandContext(ctx, "python3", e.scriptPath, "diff", basePath, modifiedPath)
	output, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			e.logger.Error("python script failed",
				zap.String("stderr", string(exitErr.Stderr)),
				zap.Error(err),
			)
			return nil, fmt.Errorf("%w: %s", ErrPythonScriptFailed, string(exitErr.Stderr))
		}
		return nil, fmt.Errorf("failed to execute python script: %w", err)
	}

	var delta Delta
	if err := json.Unmarshal(output, &delta); err != nil {
		e.logger.Error("failed to parse delta JSON",
			zap.String("output", string(output)),
			zap.Error(err),
		)
		return nil, fmt.Errorf("%w: %v", ErrInvalidDelta, err)
	}

	e.logger.Info("USD diff computed successfully",
		zap.Int("change_count", len(delta.Changes)),
	)

	return &delta, nil
}

// ParseDependencies 解析 USD 文件的依赖关系
func (e *Executor) ParseDependencies(ctx context.Context, layerPath string) ([]string, error) {
	e.logger.Info("parsing USD dependencies",
		zap.String("layer_path", layerPath),
	)

	cmd := exec.CommandContext(ctx, "python3", e.scriptPath, "deps", layerPath)
	output, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			e.logger.Error("python script failed",
				zap.String("stderr", string(exitErr.Stderr)),
				zap.Error(err),
			)
			return nil, fmt.Errorf("%w: %s", ErrPythonScriptFailed, string(exitErr.Stderr))
		}
		return nil, fmt.Errorf("failed to execute python script: %w", err)
	}

	var dependencies []string
	if err := json.Unmarshal(output, &dependencies); err != nil {
		e.logger.Error("failed to parse dependencies JSON",
			zap.String("output", string(output)),
			zap.Error(err),
		)
		return nil, fmt.Errorf("failed to parse dependencies: %w", err)
	}

	e.logger.Info("dependencies parsed successfully",
		zap.Int("count", len(dependencies)),
		zap.Strings("dependencies", dependencies),
	)

	return dependencies, nil
}

// ApplyDelta 将 Delta 应用到 USD Layer 文件
func (e *Executor) ApplyDelta(ctx context.Context, layerPath string, delta *Delta) error {
	e.logger.Info("applying delta to USD layer",
		zap.String("layer_path", layerPath),
		zap.Int("change_count", len(delta.Changes)),
	)

	// 序列化 Delta 为 JSON
	deltaJSON, err := json.Marshal(delta)
	if err != nil {
		return fmt.Errorf("failed to marshal delta: %w", err)
	}

	cmd := exec.CommandContext(ctx, "python3", e.scriptPath, "apply-delta", layerPath, string(deltaJSON))
	output, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			e.logger.Error("python script failed to apply delta",
				zap.String("stderr", string(exitErr.Stderr)),
				zap.Error(err),
			)
			return fmt.Errorf("%w: %s", ErrDeltaApplyFailed, string(exitErr.Stderr))
		}
		return fmt.Errorf("failed to execute python script: %w", err)
	}

	// 解析结果
	var result map[string]interface{}
	if err := json.Unmarshal(output, &result); err != nil {
		e.logger.Error("failed to parse apply-delta result",
			zap.String("output", string(output)),
			zap.Error(err),
		)
		return fmt.Errorf("failed to parse result: %w", err)
	}

	e.logger.Info("delta applied successfully",
		zap.String("layer_path", layerPath),
	)

	return nil
}

// CreateLayer 创建新的 USD Layer 文件
func (e *Executor) CreateLayer(ctx context.Context, layerPath, basePath, author string) error {
	e.logger.Info("creating USD layer",
		zap.String("layer_path", layerPath),
		zap.String("base_path", basePath),
		zap.String("author", author),
	)

	// 构建命令参数
	args := []string{e.scriptPath, "create-layer", layerPath}
	if basePath != "" {
		args = append(args, basePath)
	} else {
		args = append(args, "")
	}
	args = append(args, author)

	cmd := exec.CommandContext(ctx, "python3", args...)
	output, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			e.logger.Error("python script failed to create layer",
				zap.String("stderr", string(exitErr.Stderr)),
				zap.Error(err),
			)
			return fmt.Errorf("%w: %s", ErrLayerCreateFailed, string(exitErr.Stderr))
		}
		return fmt.Errorf("failed to execute python script: %w", err)
	}

	// 解析结果
	var result map[string]interface{}
	if err := json.Unmarshal(output, &result); err != nil {
		e.logger.Error("failed to parse create-layer result",
			zap.String("output", string(output)),
			zap.Error(err),
		)
		return fmt.Errorf("failed to parse result: %w", err)
	}

	e.logger.Info("USD layer created successfully",
		zap.String("layer_path", layerPath),
	)

	return nil
}

// GetLayerInfo 获取 USD Layer 的详细信息
func (e *Executor) GetLayerInfo(ctx context.Context, layerPath string) (*LayerInfo, error) {
	e.logger.Info("getting USD layer info",
		zap.String("layer_path", layerPath),
	)

	cmd := exec.CommandContext(ctx, "python3", e.scriptPath, "info", layerPath)
	output, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			e.logger.Error("python script failed",
				zap.String("stderr", string(exitErr.Stderr)),
				zap.Error(err),
			)
			return nil, fmt.Errorf("%w: %s", ErrPythonScriptFailed, string(exitErr.Stderr))
		}
		return nil, fmt.Errorf("failed to execute python script: %w", err)
	}

	var info LayerInfo
	if err := json.Unmarshal(output, &info); err != nil {
		e.logger.Error("failed to parse layer info JSON",
			zap.String("output", string(output)),
			zap.Error(err),
		)
		return nil, fmt.Errorf("failed to parse layer info: %w", err)
	}

	e.logger.Info("layer info retrieved successfully",
		zap.String("layer_path", layerPath),
		zap.Int("prim_count", info.PrimCount),
	)

	return &info, nil
}
