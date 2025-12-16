package game

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"time"

	"github.com/vamotec/nebula/pkg/storage"
	"github.com/vamotec/nebula/pkg/storage/database"
)

type SaveGameService struct {
	storage *storage.MinIOStorage
	db      *database.Database
}

func NewSaveGameService(storage *storage.MinIOStorage, db *database.Database) *SaveGameService {
	return &SaveGameService{
		storage: storage,
		db:      db,
	}
}

// UploadSave 上传存档
func (s *SaveGameService) UploadSave(ctx context.Context, deviceID string, file []byte, metadata SaveGameMetadata) (*SaveGameResponse, error) {
	// 计算文件哈希
	hash := sha256.Sum256(file)
	fileHash := hex.EncodeToString(hash[:])

	// 检查是否已存在（去重）
	existing, err := s.db.FindSaveGameByHash(fileHash)
	if err == nil && existing != nil {
		// 文件已存在，返回现有记录
		return toSaveGameResponse(existing), nil
	}

	// 构建对象路径
	objectName := fmt.Sprintf("bg3-saves/%s/%s/%s.zip",
		deviceID,
		time.Now().Format("2006/01/02"),
		fileHash,
	)

	// 上传到对象存储（使用 MinIOStorage 的 UploadFile 方法）
	reader := bytes.NewReader(file)
	uploadResult, err := s.storage.UploadFile(
		ctx,
		objectName,
		reader,
		int64(len(file)),
		"application/octet-stream", // BG3 存档文件类型
	)
	if err != nil {
		return nil, fmt.Errorf("failed to upload to storage: %w", err)
	}

	// 保存元数据到数据库
	save := &database.SaveGame{
		ID:          generateID(),
		Timestamp:   time.Now(),
		FileHash:    fileHash,
		StoragePath: uploadResult.ObjectName, // 使用实际上传的对象名
		FileName:    metadata.FileName,
		FileSize:    uploadResult.Size, // 使用实际上传的大小
		DeviceID:    deviceID,
		GameTime:    metadata.GameTime,
		Notes:       metadata.Notes,
	}

	if err := s.db.InsertSaveGame(ctx, save); err != nil {
		return nil, fmt.Errorf("failed to save metadata: %w", err)
	}

	return toSaveGameResponse(save), nil
}

// ListSaves 获取存档列表
func (s *SaveGameService) ListSaves(ctx context.Context, deviceID string, limit int) ([]*SaveGameResponse, error) {
	offset := 0 // 可以后续支持分页

	var saves []database.SaveGame
	var err error

	if deviceID != "" {
		saves, err = s.db.ListSaveGamesByDevice(deviceID, limit, offset)
	} else {
		saves, err = s.db.ListSaveGames(limit, offset)
	}

	if err != nil {
		return nil, err
	}

	// 转换为响应格式
	result := make([]*SaveGameResponse, len(saves))
	for i := range saves {
		result[i] = toSaveGameResponse(&saves[i])
	}

	return result, nil
}

// DownloadSave 下载存档
func (s *SaveGameService) DownloadSave(ctx context.Context, saveID string) ([]byte, error) {
	save, err := s.db.FindSaveGameByID(saveID)
	if err != nil {
		return nil, fmt.Errorf("save not found: %w", err)
	}

	// 使用 MinIOStorage 的 DownloadFile 方法
	reader, err := s.storage.DownloadFile(ctx, save.StoragePath, "") // 不指定版本，使用最新版本
	if err != nil {
		return nil, fmt.Errorf("failed to download from storage: %w", err)
	}
	defer reader.Close()

	// 读取全部数据
	data, err := io.ReadAll(reader)
	if err != nil {
		return nil, fmt.Errorf("failed to read download data: %w", err)
	}

	return data, nil
}

// DeleteSave 删除存档
func (s *SaveGameService) DeleteSave(ctx context.Context, saveID string, deviceID string) error {
	save, err := s.db.FindSaveGameByID(saveID)
	if err != nil {
		return fmt.Errorf("save not found: %w", err)
	}

	// 验证权限：只能删除自己设备的存档
	if deviceID != "" && save.DeviceID != deviceID {
		return fmt.Errorf("permission denied: cannot delete save from another device")
	}

	// 软删除数据库记录
	if err := s.db.DeleteSaveGame(saveID); err != nil {
		return fmt.Errorf("failed to delete metadata: %w", err)
	}

	// 可选：从对象存储中删除（使用 MinIOStorage 的 DeleteFile 方法）
	// 注意：如果想保留数据，可以注释掉这部分，只做软删除
	if err := s.storage.DeleteFile(ctx, save.StoragePath); err != nil {
		// 记录错误但不影响主流程
		// 可以使用 logger 记录：s.logger.Warn("failed to delete from storage", zap.Error(err))
		return fmt.Errorf("failed to delete from storage: %w", err)
	}

	return nil
}

// GetLatestSave 获取最新存档
func (s *SaveGameService) GetLatestSave(ctx context.Context, deviceID string) (*SaveGameResponse, error) {
	save, err := s.db.GetLatestSaveGameByDevice(deviceID)
	if err != nil {
		return nil, err
	}
	return toSaveGameResponse(save), nil
}

// GetSaveInfo 获取存档信息（包括存储信息）
func (s *SaveGameService) GetSaveInfo(ctx context.Context, saveID string) (*SaveGameResponse, error) {
	save, err := s.db.FindSaveGameByID(saveID)
	if err != nil {
		return nil, fmt.Errorf("save not found: %w", err)
	}

	// 可选：从对象存储获取最新信息
	objectInfo, err := s.storage.GetObjectInfo(ctx, save.StoragePath)
	if err != nil {
		// 如果获取失败，仍然返回数据库中的信息
		return toSaveGameResponse(save), nil
	}

	// 合并存储信息
	response := toSaveGameResponse(save)
	response.FileSize = objectInfo.Size // 使用存储中的实际大小

	return response, nil
}

// toSaveGameResponse 将数据库模型转换为响应模型
func toSaveGameResponse(save *database.SaveGame) *SaveGameResponse {
	return &SaveGameResponse{
		ID:          save.ID,
		Timestamp:   save.Timestamp,
		FileHash:    save.FileHash,
		StoragePath: save.StoragePath,
		FileName:    save.FileName,
		FileSize:    save.FileSize,
		DeviceID:    save.DeviceID,
		GameTime:    save.GameTime,
		Notes:       save.Notes,
		CreatedAt:   save.CreatedAt,
	}
}

func generateID() string {
	return fmt.Sprintf("save_%d", time.Now().UnixNano())
}
