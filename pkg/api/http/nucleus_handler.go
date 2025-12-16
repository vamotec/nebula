package http

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/vamotec/nebula/pkg/auth"
	"github.com/vamotec/nebula/pkg/collab"
	"github.com/vamotec/nebula/pkg/nucleus"
	"github.com/vamotec/nebula/pkg/storage"
	"github.com/vamotec/nebula/pkg/storage/database"
	"github.com/vamotec/nebula/pkg/usd"
	"go.uber.org/zap"
)

// NucleusHandler Omniverse Nucleus 兼容的 HTTP 处理器
type NucleusHandler struct {
	adapter           *nucleus.Adapter
	collabEngine      *collab.Engine
	storage           *storage.MinIOStorage
	db                *database.Database
	permissionChecker *auth.PermissionChecker
	logger            *zap.Logger
}

// NewNucleusHandler 创建 Nucleus HTTP 处理器
func NewNucleusHandler(
	adapter *nucleus.Adapter,
	collabEngine *collab.Engine,
	storage *storage.MinIOStorage,
	db *database.Database,
	permissionChecker *auth.PermissionChecker,
	logger *zap.Logger,
) *NucleusHandler {
	return &NucleusHandler{
		adapter:           adapter,
		collabEngine:      collabEngine,
		storage:           storage,
		db:                db,
		permissionChecker: permissionChecker,
		logger:            logger,
	}
}

// ServeHTTP 路由分发
func (h *NucleusHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// 记录请求
	h.logger.Info("nucleus HTTP request",
		zap.String("method", r.Method),
		zap.String("path", r.URL.Path),
		zap.String("query", r.URL.RawQuery),
	)

	// 路由分发
	path := strings.TrimPrefix(r.URL.Path, "/omni")

	switch {
	case path == "/stat":
		h.handleStat(w, r)
	case path == "/list":
		h.handleList(w, r)
	case path == "/download":
		h.handleDownload(w, r)
	case path == "/upload":
		h.handleUpload(w, r)
	case path == "/copy":
		h.handleCopy(w, r)
	case path == "/move":
		h.handleMove(w, r)
	case path == "/delete":
		h.handleDelete(w, r)
	case path == "/open":
		h.handleOpenStage(w, r)
	case path == "/apply-delta":
		h.handleApplyDelta(w, r)
	case path == "/session":
		h.handleGetSession(w, r)
	default:
		h.errorResponse(w, http.StatusNotFound, "endpoint not found")
	}
}

// handleStat 获取文件/目录信息
// GET /omni/stat?path=/Projects/scene.usd&project_id=xxx
func (h *NucleusHandler) handleStat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		h.errorResponse(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	path := r.URL.Query().Get("path")
	if path == "" {
		h.errorResponse(w, http.StatusBadRequest, "path parameter required")
		return
	}

	// 获取项目 ID（必需）
	projectID := r.URL.Query().Get("project_id")
	if projectID == "" {
		projectID = "default" // 默认项目
	}

	// 权限检查
	if _, err := h.checkPermission(r, projectID, auth.FileOpRead); err != nil {
		h.errorResponse(w, http.StatusForbidden, fmt.Sprintf("permission denied: %v", err))
		return
	}

	h.logger.Info("stat request",
		zap.String("path", path),
		zap.String("project_id", projectID))

	ctx := r.Context()

	// 优先从数据库查询（包含完整元数据）
	meta, err := h.db.GetFileMetadataByPath(path)
	if err == nil {
		// 数据库中找到文件
		response := map[string]interface{}{
			"path":         meta.Path,
			"type":         "file",
			"size":         meta.Size,
			"mtime":        meta.ModifiedAt.Unix(),
			"created":      meta.CreatedAt.Unix(),
			"version":      meta.Version,
			"content_type": meta.ContentType,
			"checksum":     meta.ChecksumMD5,
			"is_usd_file":  meta.IsUSDFile,
		}
		h.jsonResponse(w, http.StatusOK, response)
		return
	}

	// 如果数据库中没有，检查是否是 sql.ErrNoRows（文件不存在）还是其他错误
	if !errors.Is(err, sql.ErrNoRows) {
		h.logger.Error("failed to query database", zap.Error(err))
		h.errorResponse(w, http.StatusInternalServerError, fmt.Sprintf("database error: %v", err))
		return
	}

	// 数据库中没有，尝试从 MinIO 查询（对于未入库的文件）
	objectInfo, err := h.storage.GetObjectInfo(ctx, strings.TrimPrefix(path, "/"))
	if err != nil {
		h.logger.Warn("file not found in database or storage",
			zap.String("path", path),
			zap.Error(err),
		)
		h.errorResponse(w, http.StatusNotFound, fmt.Sprintf("file not found: %s", path))
		return
	}

	// 从 MinIO 获取到信息，返回基本信息
	var mtime int64
	if t, ok := objectInfo.LastModified.(time.Time); ok {
		mtime = t.Unix()
	}

	response := map[string]interface{}{
		"path":         path,
		"type":         "file",
		"size":         objectInfo.Size,
		"mtime":        mtime,
		"content_type": objectInfo.ContentType,
		"etag":         objectInfo.ETag,
	}

	h.jsonResponse(w, http.StatusOK, response)
}

// handleList 列出目录内容
// GET /omni/list?path=/Projects
func (h *NucleusHandler) handleList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		h.errorResponse(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	path := r.URL.Query().Get("path")
	if path == "" {
		path = "/"
	}

	h.logger.Info("list request", zap.String("path", path))

	ctx := r.Context()

	// 从数据库查询该路径下的文件
	files, err := h.db.ListFilesByPathPrefix(path, 1000, 0)
	if err != nil {
		h.logger.Error("failed to list files from database", zap.Error(err))
		h.errorResponse(w, http.StatusInternalServerError, fmt.Sprintf("database error: %v", err))
		return
	}

	// 构建响应项
	items := make([]map[string]interface{}, 0, len(files))
	for _, file := range files {
		item := map[string]interface{}{
			"path":         file.Path,
			"name":         extractFileName(file.Path),
			"type":         "file",
			"size":         file.Size,
			"mtime":        file.ModifiedAt.Unix(),
			"created":      file.CreatedAt.Unix(),
			"content_type": file.ContentType,
			"is_usd_file":  file.IsUSDFile,
		}
		items = append(items, item)
	}

	// 如果数据库中没有结果，尝试从 MinIO 查询
	if len(items) == 0 {
		minioObjects, err := h.storage.ListObjects(ctx, strings.TrimPrefix(path, "/"), false)
		if err != nil {
			h.logger.Warn("failed to list objects from MinIO",
				zap.String("path", path),
				zap.Error(err),
			)
		} else {
			for _, obj := range minioObjects {
				var mtime int64
				if t, ok := obj.LastModified.(time.Time); ok {
					mtime = t.Unix()
				}
				item := map[string]interface{}{
					"path":  "/" + obj.Key,
					"name":  extractFileName("/" + obj.Key),
					"type":  "file",
					"size":  obj.Size,
					"mtime": mtime,
					"etag":  obj.ETag,
				}
				items = append(items, item)
			}
		}
	}

	response := map[string]interface{}{
		"path":  path,
		"count": len(items),
		"items": items,
	}

	h.jsonResponse(w, http.StatusOK, response)
}

// extractFileName 从路径中提取文件名
func extractFileName(path string) string {
	parts := strings.Split(strings.TrimSuffix(path, "/"), "/")
	if len(parts) > 0 {
		return parts[len(parts)-1]
	}
	return path
}

// handleDownload 下载文件
// GET /omni/download?path=/Projects/scene.usd&version=xxx&project_id=xxx
func (h *NucleusHandler) handleDownload(w http.ResponseWriter, r *http.Request) {
	projectID, path := h.getProjectID(w, r)

	if _, err := h.checkPermission(r, projectID, auth.FileOpDownload); err != nil {
		h.errorResponse(w, http.StatusForbidden, fmt.Sprintf("permission denied: %v", err))
		return
	}

	versionID := r.URL.Query().Get("version")

	h.logger.Info("download request",
		zap.String("path", path),
		zap.String("version", versionID),
		zap.String("project_id", projectID),
	)

	ctx := r.Context()

	// 从 MinIO 下载文件
	objectName := strings.TrimPrefix(path, "/")
	reader, err := h.storage.DownloadFile(ctx, objectName, versionID)
	if err != nil {
		h.logger.Error("failed to download file from MinIO",
			zap.String("path", path),
			zap.Error(err),
		)
		h.errorResponse(w, http.StatusNotFound, fmt.Sprintf("file not found: %s", path))
		return
	}
	defer func() {
		if err := reader.Close(); err != nil {
			h.logger.Error("failed to close reader")
		}
	}()

	// 尝试从数据库获取元数据以设置正确的 Content-Type
	var contentType string
	meta, err := h.db.GetFileMetadataByPath(path)
	if err == nil && meta.ContentType != "" {
		contentType = meta.ContentType
	} else {
		// 默认类型
		contentType = "application/octet-stream"
		// 根据文件扩展名推测
		if strings.HasSuffix(path, ".usd") || strings.HasSuffix(path, ".usda") || strings.HasSuffix(path, ".usdc") {
			contentType = "application/x-usd"
		}
	}

	// 设置响应头
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", extractFileName(path)))

	// 如果有版本信息，添加到响应头
	if versionID != "" {
		w.Header().Set("X-Version-ID", versionID)
	}

	// 流式传输文件内容
	written, err := io.Copy(w, reader)
	if err != nil {
		h.logger.Error("failed to stream file content",
			zap.String("path", path),
			zap.Int64("bytes_written", written),
			zap.Error(err),
		)
		return
	}

	h.logger.Info("file downloaded successfully",
		zap.String("path", path),
		zap.Int64("bytes", written),
	)
}

// handleUpload 上传文件
// POST /omni/upload?path=/Projects/scene.usd&project_id=xxx
func (h *NucleusHandler) handleUpload(w http.ResponseWriter, r *http.Request) {
	projectID, path := h.getProjectID(w, r)
	// 权限检查
	userInfo, err := h.checkPermission(r, projectID, auth.FileOpUpload)
	if err != nil {
		h.errorResponse(w, http.StatusForbidden, fmt.Sprintf("permission denied: %v", err))
		return
	}

	h.logger.Info("upload request",
		zap.String("path", path),
		zap.String("project_id", projectID),
		zap.String("user_id", userInfo.UserID),
	)

	ctx := r.Context()

	// 获取 Content-Type
	contentType := r.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "application/octet-stream"
	}

	// 获取 Content-Length
	contentLength := ParseContentLength(r)

	// 上传到 MinIO（流式传输，不需要读取整个文件到内存）
	objectName := strings.TrimPrefix(path, "/")
	uploadResult, err := h.storage.UploadFile(ctx, objectName, r.Body, contentLength, contentType)
	if err != nil {
		h.logger.Error("failed to upload file to MinIO",
			zap.String("path", path),
			zap.Error(err),
		)
		h.errorResponse(w, http.StatusInternalServerError, fmt.Sprintf("failed to upload file: %v", err))
		return
	}

	h.logger.Info("file uploaded to MinIO",
		zap.String("path", path),
		zap.Int64("size", uploadResult.Size),
		zap.String("version_id", uploadResult.VersionID),
	)

	// 判断是否是 USD 文件
	isUSDFile := strings.HasSuffix(path, ".usd") ||
		strings.HasSuffix(path, ".usda") ||
		strings.HasSuffix(path, ".usdc") ||
		strings.HasSuffix(path, ".usdz")

	// 保存元数据到数据库
	meta := &database.FileMetadata{
		ID:          generateFileID(path),
		Path:        path,
		Size:        uploadResult.Size,
		ContentType: contentType,
		ChecksumMD5: uploadResult.ETag,
		Version:     1, // 新文件版本为 1
		ProjectID:   projectID,
		IsUSDFile:   isUSDFile,
	}

	if err := h.db.SaveFileMetadata(ctx, meta); err != nil {
		h.logger.Error("failed to save file metadata to database",
			zap.String("path", path),
			zap.Error(err),
		)
		// 注意：文件已经上传到 MinIO，但元数据保存失败
		// 这里可以考虑删除 MinIO 中的文件，或者记录到错误队列
	}

	// 保存文件版本记录
	version := &database.FileVersion{
		FileID:    meta.ID,
		VersionID: uploadResult.VersionID,
		CreatedAt: time.Now(),
		Author:    "unknown", // TODO: 从认证信息中获取
		Size:      uploadResult.Size,
		Checksum:  uploadResult.ETag,
	}

	if err := h.db.SaveFileVersion(ctx, version); err != nil {
		h.logger.Warn("failed to save file version",
			zap.String("path", path),
			zap.Error(err),
		)
	}

	response := map[string]interface{}{
		"path":       path,
		"size":       uploadResult.Size,
		"version_id": uploadResult.VersionID,
		"etag":       uploadResult.ETag,
		"is_usd":     isUSDFile,
		"success":    true,
	}

	h.jsonResponse(w, http.StatusOK, response)
}

// generateFileID 生成文件 ID（基于路径的哈希或直接使用路径）
func generateFileID(path string) string {
	// 简化实现：使用路径作为 ID（去掉前导斜杠）
	// 生产环境可以使用 UUID 或 hash
	return strings.TrimPrefix(path, "/")
}

// handleCopy 复制文件
// POST /omni/copy?from=/a.usd&to=/b.usd
func (h *NucleusHandler) handleCopy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		h.errorResponse(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	from := r.URL.Query().Get("from")
	to := r.URL.Query().Get("to")

	if from == "" || to == "" {
		h.errorResponse(w, http.StatusBadRequest, "from and to parameters required")
		return
	}

	h.logger.Info("copy request",
		zap.String("from", from),
		zap.String("to", to),
	)

	ctx := r.Context()

	// 1. 检查源文件是否存在（先查数据库）
	srcMeta, err := h.db.GetFileMetadataByPath(from)
	if err != nil {
		h.logger.Error("source file not found in database",
			zap.String("from", from),
			zap.Error(err),
		)
		h.errorResponse(w, http.StatusNotFound, fmt.Sprintf("source file not found: %s", from))
		return
	}

	// 2. 在 MinIO 中复制文件
	srcObjectName := strings.TrimPrefix(from, "/")
	dstObjectName := strings.TrimPrefix(to, "/")

	copiedInfo, err := h.storage.CopyFile(ctx, srcObjectName, dstObjectName)
	if err != nil {
		h.logger.Error("failed to copy file in MinIO",
			zap.String("from", from),
			zap.String("to", to),
			zap.Error(err),
		)
		h.errorResponse(w, http.StatusInternalServerError, fmt.Sprintf("failed to copy file: %v", err))
		return
	}

	// 3. 在数据库中创建目标文件的元数据记录
	dstMeta := &database.FileMetadata{
		ID:          generateFileID(to),
		Path:        to,
		Size:        srcMeta.Size,
		ContentType: srcMeta.ContentType,
		ChecksumMD5: copiedInfo.ETag,
		Version:     1, // 新复制的文件版本为 1
		ProjectID:   srcMeta.ProjectID,
		IsUSDFile:   srcMeta.IsUSDFile,
		References:  srcMeta.References,
		LayerStack:  srcMeta.LayerStack,
		Metadata:    srcMeta.Metadata,
	}

	if err := h.db.SaveFileMetadata(ctx, dstMeta); err != nil {
		h.logger.Error("failed to save destination file metadata",
			zap.String("to", to),
			zap.Error(err),
		)
		// 文件已复制但元数据保存失败
		h.errorResponse(w, http.StatusInternalServerError, fmt.Sprintf("file copied but metadata save failed: %v", err))
		return
	}

	// 4. 保存目标文件的版本记录
	version := &database.FileVersion{
		FileID:    dstMeta.ID,
		VersionID: copiedInfo.VersionID,
		CreatedAt: time.Now(),
		Author:    "unknown", // TODO: 从认证信息获取
		Size:      copiedInfo.Size,
		Checksum:  copiedInfo.ETag,
	}

	if err := h.db.SaveFileVersion(ctx, version); err != nil {
		h.logger.Warn("failed to save file version",
			zap.String("to", to),
			zap.Error(err),
		)
	}

	h.logger.Info("file copied successfully",
		zap.String("from", from),
		zap.String("to", to),
		zap.Int64("size", copiedInfo.Size),
	)

	response := map[string]interface{}{
		"from":       from,
		"to":         to,
		"size":       copiedInfo.Size,
		"version_id": copiedInfo.VersionID,
		"success":    true,
	}

	h.jsonResponse(w, http.StatusOK, response)
}

// handleMove 移动文件
// POST /omni/move?from=/a.usd&to=/b.usd
func (h *NucleusHandler) handleMove(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		h.errorResponse(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	from := r.URL.Query().Get("from")
	to := r.URL.Query().Get("to")

	if from == "" || to == "" {
		h.errorResponse(w, http.StatusBadRequest, "from and to parameters required")
		return
	}

	h.logger.Info("move request",
		zap.String("from", from),
		zap.String("to", to),
	)

	ctx := r.Context()

	// 1. 检查源文件是否存在
	srcMeta, err := h.db.GetFileMetadataByPath(from)
	if err != nil {
		h.logger.Error("source file not found",
			zap.String("from", from),
			zap.Error(err),
		)
		h.errorResponse(w, http.StatusNotFound, fmt.Sprintf("source file not found: %s", from))
		return
	}

	// 2. 在 MinIO 中复制文件到新位置
	srcObjectName := strings.TrimPrefix(from, "/")
	dstObjectName := strings.TrimPrefix(to, "/")

	copiedInfo, err := h.storage.CopyFile(ctx, srcObjectName, dstObjectName)
	if err != nil {
		h.logger.Error("failed to copy file in MinIO during move",
			zap.String("from", from),
			zap.String("to", to),
			zap.Error(err),
		)
		h.errorResponse(w, http.StatusInternalServerError, fmt.Sprintf("failed to move file: %v", err))
		return
	}

	// 3. 删除 MinIO 中的源文件
	if err := h.storage.DeleteFile(ctx, srcObjectName); err != nil {
		h.logger.Error("failed to delete source file in MinIO",
			zap.String("from", from),
			zap.Error(err),
		)
		// 注意：目标文件已创建，源文件删除失败
		// 可以考虑回滚，但这里选择继续（手动清理）
		h.logger.Warn("move partially completed: destination created but source not deleted")
	}

	// 4. 更新数据库中的文件路径（保持同一个 ID 以保留版本历史）
	srcMeta.Path = to
	srcMeta.ChecksumMD5 = copiedInfo.ETag
	srcMeta.Version++ // 增加版本号

	if err := h.db.SaveFileMetadata(ctx, srcMeta); err != nil {
		h.logger.Error("failed to update file metadata after move",
			zap.String("to", to),
			zap.Error(err),
		)
		h.errorResponse(w, http.StatusInternalServerError, fmt.Sprintf("file moved but metadata update failed: %v", err))
		return
	}

	// 5. 保存新版本记录
	version := &database.FileVersion{
		FileID:    srcMeta.ID,
		VersionID: copiedInfo.VersionID,
		CreatedAt: time.Now(),
		Author:    "unknown", // TODO: 从认证信息获取
		Size:      copiedInfo.Size,
		Checksum:  copiedInfo.ETag,
	}

	if err := h.db.SaveFileVersion(ctx, version); err != nil {
		h.logger.Warn("failed to save version after move",
			zap.String("to", to),
			zap.Error(err),
		)
	}

	h.logger.Info("file moved successfully",
		zap.String("from", from),
		zap.String("to", to),
		zap.Int64("size", copiedInfo.Size),
	)

	response := map[string]interface{}{
		"from":       from,
		"to":         to,
		"size":       copiedInfo.Size,
		"version":    srcMeta.Version,
		"version_id": copiedInfo.VersionID,
		"success":    true,
	}

	h.jsonResponse(w, http.StatusOK, response)
}

// handleDelete 删除文件
// DELETE /omni/delete?path=/Projects/scene.usd&hard=false&project_id=xxx
// 支持软删除（默认）和硬删除（hard=true）
func (h *NucleusHandler) handleDelete(w http.ResponseWriter, r *http.Request) {
	projectID, path := h.getProjectID(w, r)
	// 权限检查
	userInfo, err := h.checkPermission(r, projectID, auth.FileOpDelete)
	if err != nil {
		h.errorResponse(w, http.StatusForbidden, fmt.Sprintf("permission denied: %v", err))
		return
	}

	// 检查是否是硬删除
	hardDelete := r.URL.Query().Get("hard") == "true"

	h.logger.Info("delete request",
		zap.String("user_id", userInfo.UserID),
		zap.String("path", path),
		zap.Bool("hard_delete", hardDelete),
	)

	ctx := r.Context()

	// 1. 检查文件是否存在
	meta, err := h.db.GetFileMetadataByPath(path)
	if err != nil {
		h.logger.Error("file not found",
			zap.String("path", path),
			zap.Error(err),
		)
		h.errorResponse(w, http.StatusNotFound, fmt.Sprintf("file not found: %s", path))
		return
	}

	if hardDelete {
		// 硬删除：从 MinIO 和数据库中真正删除
		h.logger.Warn("performing hard delete",
			zap.String("path", path),
			zap.String("file_id", meta.ID),
		)

		// 删除 MinIO 中的文件
		objectName := strings.TrimPrefix(path, "/")
		if err := h.storage.DeleteFile(ctx, objectName); err != nil {
			h.logger.Error("failed to delete file from MinIO",
				zap.String("path", path),
				zap.Error(err),
			)
			h.errorResponse(w, http.StatusInternalServerError, fmt.Sprintf("failed to delete file from storage: %v", err))
			return
		}

		// 从数据库中硬删除
		if err := h.db.HardDeleteFile(meta.ID); err != nil {
			h.logger.Error("failed to hard delete file from database",
				zap.String("path", path),
				zap.Error(err),
			)
			h.errorResponse(w, http.StatusInternalServerError, fmt.Sprintf("failed to delete file metadata: %v", err))
			return
		}

		h.logger.Info("file hard deleted successfully",
			zap.String("path", path),
		)

		response := map[string]interface{}{
			"path":        path,
			"delete_type": "hard",
			"success":     true,
		}

		h.jsonResponse(w, http.StatusOK, response)
	} else {
		// 软删除：只在数据库中标记 deleted_at
		h.logger.Info("performing soft delete",
			zap.String("path", path),
			zap.String("file_id", meta.ID),
		)

		if err := h.db.DeleteFile(meta.ID); err != nil {
			h.logger.Error("failed to soft delete file",
				zap.String("path", path),
				zap.Error(err),
			)
			h.errorResponse(w, http.StatusInternalServerError, fmt.Sprintf("failed to delete file: %v", err))
			return
		}

		h.logger.Info("file soft deleted successfully",
			zap.String("path", path),
		)

		response := map[string]interface{}{
			"path":        path,
			"delete_type": "soft",
			"success":     true,
			"message":     "file marked as deleted, can be restored",
		}

		h.jsonResponse(w, http.StatusOK, response)
	}
}

// handleOpenStage 打开 USD Stage（创建协作会话）
// POST /omni/open
// Body: {"url": "omni://server/Projects/scene.usd", "user_id": "alice"}
func (h *NucleusHandler) handleOpenStage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		h.errorResponse(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req struct {
		URL    string `json:"url"`
		UserID string `json:"user_id"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.errorResponse(w, http.StatusBadRequest, fmt.Sprintf("invalid JSON: %v", err))
		return
	}

	if req.URL == "" || req.UserID == "" {
		h.errorResponse(w, http.StatusBadRequest, "url and user_id required")
		return
	}

	h.logger.Info("open stage request",
		zap.String("url", req.URL),
		zap.String("user_id", req.UserID),
	)

	// 调用 adapter 打开 Stage
	stageInfo, err := h.adapter.OpenStage(req.URL, req.UserID)
	if err != nil {
		h.errorResponse(w, http.StatusInternalServerError, fmt.Sprintf("failed to open stage: %v", err))
		return
	}

	response := map[string]interface{}{
		"stage_id":     stageInfo.StageID,
		"session_id":   stageInfo.SessionID,
		"root_layer":   stageInfo.RootLayer,
		"user_layer":   stageInfo.UserLayer,
		"dependencies": stageInfo.Dependencies,
	}

	h.jsonResponse(w, http.StatusOK, response)
}

// handleApplyDelta 应用增量修改
// POST /omni/apply-delta
// Body: {"session_id": "xxx", "user_id": "alice", "delta": {...}}
func (h *NucleusHandler) handleApplyDelta(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		h.errorResponse(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req struct {
		SessionID string     `json:"session_id"`
		UserID    string     `json:"user_id"`
		Delta     *usd.Delta `json:"delta"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.errorResponse(w, http.StatusBadRequest, fmt.Sprintf("invalid JSON: %v", err))
		return
	}

	if req.SessionID == "" || req.UserID == "" || req.Delta == nil {
		h.errorResponse(w, http.StatusBadRequest, "session_id, user_id and delta required")
		return
	}

	h.logger.Info("apply delta request",
		zap.String("session_id", req.SessionID),
		zap.String("user_id", req.UserID),
		zap.Int("changes", len(req.Delta.Changes)),
	)

	// 调用 collab.Engine 的 ApplyDelta 方法（已实现）
	if err := h.collabEngine.ApplyDelta(req.SessionID, req.UserID, req.Delta); err != nil {
		h.errorResponse(w, http.StatusInternalServerError, fmt.Sprintf("failed to apply delta: %v", err))
		return
	}

	response := map[string]interface{}{
		"success": true,
		"message": "delta applied successfully",
	}

	h.jsonResponse(w, http.StatusOK, response)
}

// handleGetSession 获取会话信息
// GET /omni/session?session_id=xxx
func (h *NucleusHandler) handleGetSession(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		h.errorResponse(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	sessionID := r.URL.Query().Get("session_id")
	if sessionID == "" {
		h.errorResponse(w, http.StatusBadRequest, "session_id parameter required")
		return
	}

	h.logger.Info("get session request", zap.String("session_id", sessionID))

	// 从 collab engine 获取会话信息
	session, err := h.collabEngine.GetSession(sessionID)
	if err != nil {
		h.logger.Error("session not found",
			zap.String("session_id", sessionID),
			zap.Error(err),
		)
		h.errorResponse(w, http.StatusNotFound, fmt.Sprintf("session not found: %s", sessionID))
		return
	}

	// 构建参与者列表
	participants := make([]map[string]interface{}, 0, len(session.Participants))
	for userID, user := range session.Participants {
		participants = append(participants, map[string]interface{}{
			"user_id":   userID,
			"joined_at": user.JoinedAt.Unix(),
		})
	}

	// 构建用户层映射
	userLayers := make(map[string]string)
	for userID, layer := range session.UserLayers {
		userLayers[userID] = layer
	}

	// 获取锁信息（如果 LockManager 可访问）
	var activeLocks []map[string]interface{}
	// 注意：LockManager 的内部状态可能需要专门的方法来访问
	// 这里先返回基本信息，如果需要详细锁信息，可以给 LockManager 添加 GetAllLocks 方法

	response := map[string]interface{}{
		"session_id":   session.ID,
		"stage_url":    session.StageURL,
		"base_layers":  session.BaseLayers,
		"user_layers":  userLayers,
		"participants": participants,
		"created_at":   session.CreatedAt.Unix(),
	}

	// 如果有最后的 Delta 信息
	if session.LastDelta != nil {
		response["last_delta"] = map[string]interface{}{
			"layer_path": session.LastDelta.LayerPath,
			"author":     session.LastDelta.Author,
			"timestamp":  session.LastDelta.Timestamp.Unix(),
			"changes":    len(session.LastDelta.Changes),
		}
		response["last_delta_time"] = session.LastDeltaTime.Unix()
	}

	// 如果需要锁信息，可以添加
	if len(activeLocks) > 0 {
		response["active_locks"] = activeLocks
	}

	h.jsonResponse(w, http.StatusOK, response)
}

// jsonResponse 发送 JSON 响应
func (h *NucleusHandler) jsonResponse(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)

	if err := json.NewEncoder(w).Encode(data); err != nil {
		h.logger.Error("failed to encode JSON response", zap.Error(err))
	}
}

// errorResponse 发送错误响应
func (h *NucleusHandler) errorResponse(w http.ResponseWriter, status int, message string) {
	h.logger.Warn("error response",
		zap.Int("status", status),
		zap.String("message", message),
	)

	response := map[string]interface{}{
		"error":   true,
		"message": message,
		"status":  status,
	}

	h.jsonResponse(w, status, response)
}

// ParseContentLength 解析 Content-Length
func ParseContentLength(r *http.Request) int64 {
	if cl := r.Header.Get("Content-Length"); cl != "" {
		if length, err := strconv.ParseInt(cl, 10, 64); err == nil {
			return length
		}
	}
	return -1
}

// checkPermission 检查用户权限
func (h *NucleusHandler) checkPermission(r *http.Request, projectID string, operation auth.FileOperation) (*auth.UserInfo, error) {
	// 从 context 获取用户信息
	userInfo, ok := GetUserInfo(r.Context())
	if !ok {
		h.logger.Warn("permission check failed: no user information",
			zap.String("operation", string(operation)),
			zap.String("project_id", projectID),
		)
		return nil, fmt.Errorf("unauthorized: no user information")
	}

	// 检查权限
	if err := h.permissionChecker.CheckFileOperation(userInfo, projectID, operation); err != nil {
		h.logger.Warn("permission check failed",
			zap.String("user_id", userInfo.UserID),
			zap.String("operation", string(operation)),
			zap.String("project_id", projectID),
			zap.Error(err),
		)
		return nil, err
	}

	h.logger.Debug("permission check passed",
		zap.String("user_id", userInfo.UserID),
		zap.String("operation", string(operation)),
		zap.String("project_id", projectID),
	)

	return userInfo, nil
}

// 辅助函数
func (h *NucleusHandler) getProjectID(w http.ResponseWriter, r *http.Request) (string, string) {
	if r.Method != http.MethodGet {
		h.errorResponse(w, http.StatusMethodNotAllowed, "method not allowed")
		return "", ""
	}

	path := r.URL.Query().Get("path")
	if path == "" {
		h.errorResponse(w, http.StatusBadRequest, "path parameter required")
		return "", ""
	}

	projectID := r.URL.Query().Get("project_id")
	if projectID == "" {
		projectID = "default"
	}

	return projectID, path
}
