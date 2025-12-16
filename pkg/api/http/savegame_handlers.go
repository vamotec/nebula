package http

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/vamotec/nebula/pkg/game"
)

type SaveGameHandlers struct {
	service *game.SaveGameService
}

func NewSaveGameHandlers(service *game.SaveGameService) *SaveGameHandlers {
	return &SaveGameHandlers{service: service}
}

// SetupRoutes 设置路由
func (h *SaveGameHandlers) SetupRoutes(r chi.Router) {
	r.Post("/upload", h.handleUploadSave)
	r.Get("/list", h.handleListSaves)
	r.Get("/{id}/download", h.handleDownloadSave)
	r.Delete("/{id}", h.handleDeleteSave)
}

// handleUploadSave 上传存档
func (h *SaveGameHandlers) handleUploadSave(w http.ResponseWriter, r *http.Request) {
	// 解析表单
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		respondError(w, http.StatusBadRequest, "Failed to parse form: "+err.Error())
		return
	}

	// 获取文件
	file, header, err := r.FormFile("file")
	if err != nil {
		respondError(w, http.StatusBadRequest, "Failed to get file: "+err.Error())
		return
	}
	defer file.Close()

	// 读取文件内容
	data, err := io.ReadAll(file)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to read file: "+err.Error())
		return
	}

	// 获取设备 ID
	deviceID := r.Header.Get("X-Device-ID")
	if deviceID == "" {
		respondError(w, http.StatusBadRequest, "X-Device-ID header is required")
		return
	}

	// 构建元数据
	metadata := game.SaveGameMetadata{
		FileName: header.Filename,
		GameTime: parseIntFromForm(r, "game_time"),
		Notes:    r.FormValue("notes"),
	}

	// 调用服务层
	save, err := h.service.UploadSave(r.Context(), deviceID, data, metadata)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to upload save: "+err.Error())
		return
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"save":    save,
		"message": "Upload successful",
	})
}

// handleListSaves 获取存档列表
func (h *SaveGameHandlers) handleListSaves(w http.ResponseWriter, r *http.Request) {
	limitStr := r.URL.Query().Get("limit")
	limit := 50
	if limitStr != "" {
		if l, err := strconv.Atoi(limitStr); err == nil && l > 0 {
			limit = l
		}
	}

	deviceID := r.Header.Get("X-Device-ID")

	saves, err := h.service.ListSaves(r.Context(), deviceID, limit)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to list saves: "+err.Error())
		return
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"saves": saves,
		"total": len(saves),
	})
}

// handleDownloadSave 下载存档
func (h *SaveGameHandlers) handleDownloadSave(w http.ResponseWriter, r *http.Request) {
	saveID := chi.URLParam(r, "id") // 从 URL 提取 ID

	data, err := h.service.DownloadSave(r.Context(), saveID)
	if err != nil {
		respondError(w, http.StatusNotFound, "Save not found: "+err.Error())
		return
	}

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "attachment; filename="+saveID+".zip")
	w.WriteHeader(http.StatusOK)
	w.Write(data)
}

// handleDeleteSave 删除存档
func (h *SaveGameHandlers) handleDeleteSave(w http.ResponseWriter, r *http.Request) {
	saveID := chi.URLParam(r, "id")
	deviceID := r.Header.Get("X-Device-ID")

	if err := h.service.DeleteSave(r.Context(), saveID, deviceID); err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to delete save: "+err.Error())
		return
	}

	respondJSON(w, http.StatusOK, map[string]string{
		"message": "Save deleted successfully",
	})
}

// 辅助函数
func respondJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}

func respondError(w http.ResponseWriter, status int, message string) {
	respondJSON(w, status, map[string]string{"error": message})
}

func parseIntFromForm(r *http.Request, key string) int {
	val := r.FormValue(key)
	if val == "" {
		return 0
	}
	i, _ := strconv.Atoi(val)
	return i
}
