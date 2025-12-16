package nucleus

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/vamotec/nebula/pkg/collab"
	"github.com/vamotec/nebula/pkg/storage"
	"github.com/vamotec/nebula/pkg/usd"
	"go.uber.org/zap"
)

// Adapter Omniverse Nucleus 适配器
type Adapter struct {
	storage     *storage.MinIOStorage
	collab      *collab.Engine
	logger      *zap.Logger
	usdExecutor *usd.Executor // USD 脚本执行器
}

// NewAdapter 创建 Nucleus 适配器
func NewAdapter(
	storage *storage.MinIOStorage,
	collabEngine *collab.Engine,
	logger *zap.Logger,
) *Adapter {
	return &Adapter{
		storage:     storage,
		collab:      collabEngine,
		logger:      logger,
		usdExecutor: usd.NewExecutor(logger),
	}
}

// OpenStage 打开 USD Stage
func (a *Adapter) OpenStage(omniURL, userID string) (*StageInfo, error) {
	// 解析 omni:// URL
	parsedURL, err := ParseOmniURL(omniURL)
	if err != nil {
		return nil, fmt.Errorf("invalid omni URL: %w", err)
	}

	a.logger.Info("opening stage",
		zap.String("omni_url", omniURL),
		zap.String("user_id", userID),
	)

	// 步骤1: 从 MinIO 下载根 Layer 到临时文件
	ctx := context.Background()
	layerPath := parsedURL.Path

	// 创建临时目录
	tempDir, err := os.MkdirTemp("", "usd-stage-*")
	if err != nil {
		return nil, fmt.Errorf("failed to create temp directory: %w", err)
	}
	defer func() {
		if err := os.RemoveAll(tempDir); err != nil {
			a.logger.Error("failed to remove temp directory", zap.Error(err))
		}
	}()

	// 下载 USD 文件
	tempFilePath := filepath.Join(tempDir, filepath.Base(layerPath))
	object, err := a.storage.DownloadFile(ctx, layerPath, "")
	if err != nil {
		return nil, fmt.Errorf("failed to download layer from MinIO: %w", err)
	}
	defer func() {
		if err := object.Close(); err != nil {
			a.logger.Error("failed to close object", zap.Error(err))
		}
	}()

	// 写入临时文件
	tempFile, err := os.Create(tempFilePath)
	if err != nil {
		return nil, fmt.Errorf("failed to create temp file: %w", err)
	}

	written, err := tempFile.ReadFrom(object)
	if err := tempFile.Close(); err != nil {
		a.logger.Error("failed to close temp file", zap.Error(err))
	}
	if err != nil {
		return nil, fmt.Errorf("failed to write temp file: %w", err)
	}

	a.logger.Info("downloaded USD layer to temp file",
		zap.String("layer_path", layerPath),
		zap.String("temp_file", tempFilePath),
		zap.Int64("size", written),
	)

	// 步骤2: 解析依赖
	dependencies, err := a.ResolveDependencies(tempFilePath)
	if err != nil {
		a.logger.Warn("failed to resolve dependencies, continuing without deps",
			zap.String("layer_path", layerPath),
			zap.Error(err),
		)
		dependencies = []string{}
	}

	a.logger.Info("resolved USD dependencies",
		zap.String("layer_path", layerPath),
		zap.Int("count", len(dependencies)),
		zap.Strings("dependencies", dependencies),
	)

	// 步骤3: 创建或加入协同会话
	// 使用 layerPath 作为 StageURL
	session, err := a.collab.CreateSession(layerPath, []string{userID})
	if err != nil {
		return nil, fmt.Errorf("failed to create collaboration session: %w", err)
	}

	a.logger.Info("created collaboration session",
		zap.String("session_id", session.ID),
		zap.String("stage_url", layerPath),
		zap.String("user_id", userID),
	)

	// 步骤4: 获取用户编辑 Layer
	userLayer, exists := session.UserLayers[userID]
	if !exists {
		return nil, fmt.Errorf("user layer not assigned for user: %s", userID)
	}

	// 返回完整的 StageInfo
	return &StageInfo{
		StageID:      session.ID,
		RootLayer:    layerPath,
		Dependencies: dependencies,
		SessionID:    session.ID,
		UserLayer:    userLayer,
	}, nil
}

// ResolveDependencies 解析 USD 依赖
func (a *Adapter) ResolveDependencies(layerPath string) ([]string, error) {
	// 检查文件是否存在
	if _, err := os.Stat(layerPath); os.IsNotExist(err) {
		return nil, fmt.Errorf("layer file not found: %s", layerPath)
	}

	// 使用 USD Executor 解析依赖
	ctx := context.Background()
	dependencies, err := a.usdExecutor.ParseDependencies(ctx, layerPath)
	if err != nil {
		return nil, err
	}

	return dependencies, nil
}

// StageInfo Stage 信息
type StageInfo struct {
	StageID      string
	RootLayer    string
	Dependencies []string
	SessionID    string
	UserLayer    string // 用户编辑 Layer 路径
}

// OmniURL omni:// URL 结构
type OmniURL struct {
	Scheme string
	Host   string
	Path   string
}

// ParseOmniURL 解析 omni:// URL
func ParseOmniURL(url string) (*OmniURL, error) {
	// omni://nebula-server/projects/robot-sim/scene.usd
	parts := strings.SplitN(url, "://", 2)
	if len(parts) != 2 || parts[0] != "omni" {
		return nil, fmt.Errorf("invalid scheme: expected 'omni', got '%s'", parts[0])
	}

	hostPath := strings.SplitN(parts[1], "/", 2)
	if len(hostPath) != 2 {
		return nil, fmt.Errorf("invalid URL format")
	}

	return &OmniURL{
		Scheme: "omni",
		Host:   hostPath[0],
		Path:   "/" + hostPath[1],
	}, nil
}
