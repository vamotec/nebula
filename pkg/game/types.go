package game

import "time"

// SaveGameMetadata 上传存档时的元数据（用于 API 传递）
type SaveGameMetadata struct {
	FileName string `json:"file_name"`
	GameTime int    `json:"game_time,omitempty"`
	Notes    string `json:"notes,omitempty"`
}

// SaveGameResponse 存档响应（返回给客户端）
type SaveGameResponse struct {
	ID          string    `json:"id"`
	Timestamp   time.Time `json:"timestamp"`
	FileHash    string    `json:"file_hash"`
	StoragePath string    `json:"storage_path"`
	FileName    string    `json:"file_name"`
	FileSize    int64     `json:"file_size"`
	DeviceID    string    `json:"device_id"`
	GameTime    int       `json:"game_time,omitempty"`
	Notes       string    `json:"notes,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// SaveGameListResponse 存档列表响应
type SaveGameListResponse struct {
	Saves []*SaveGameResponse `json:"saves"`
	Total int                 `json:"total"`
}

// ErrorResponse 错误响应
type ErrorResponse struct {
	Error   string `json:"error"`
	Message string `json:"message,omitempty"`
}
