package websocket

import (
	"encoding/json"
	"time"

	"github.com/vamotec/nebula/pkg/usd"
)

// MessageType WebSocket 消息类型
type MessageType string

const (
	// MessageTypeAuth Client -> Server 消息
	MessageTypeAuth         MessageType = "auth"          // 认证
	MessageTypeJoinSession  MessageType = "join_session"  // 加入会话
	MessageTypeLeaveSession MessageType = "leave_session" // 离开会话
	MessageTypeApplyDelta   MessageType = "apply_delta"   // 应用 Delta
	MessageTypeAcquireLock  MessageType = "acquire_lock"  // 获取锁
	MessageTypeReleaseLock  MessageType = "release_lock"  // 释放锁
	MessageTypePing         MessageType = "ping"          // 心跳
	MessageTypeUndo         MessageType = "undo"          // 撤销
	MessageTypeRedo         MessageType = "redo"          // 重做

	// MessageTypeAuthResult Server -> Client 消息
	MessageTypeAuthResult     MessageType = "auth_result"     // 认证结果
	MessageTypeSessionJoined  MessageType = "session_joined"  // 会话加入成功
	MessageTypeDeltaBroadcast MessageType = "delta_broadcast" // Delta 广播
	MessageTypeLockUpdate     MessageType = "lock_update"     // 锁状态更新
	MessageTypeSessionUpdate  MessageType = "session_update"  // 会话状态更新
	MessageTypeError          MessageType = "error"           // 错误消息
	MessageTypePong           MessageType = "pong"            // 心跳响应
	MessageTypeUserJoined     MessageType = "user_joined"     // 用户加入
	MessageTypeUserLeft       MessageType = "user_left"       // 用户离开
)

// Message WebSocket 消息
type Message struct {
	Type      MessageType     `json:"type"`
	RequestID string          `json:"request_id,omitempty"` // 用于请求-响应匹配
	Timestamp time.Time       `json:"timestamp"`
	Data      json.RawMessage `json:"data,omitempty"`
}

// AuthMessage 认证消息
type AuthMessage struct {
	Token  string `json:"token"`   // JWT token
	UserID string `json:"user_id"` // 用户 ID
}

// AuthResultMessage 认证结果
type AuthResultMessage struct {
	Success bool   `json:"success"`
	UserID  string `json:"user_id"`
	Message string `json:"message,omitempty"`
}

// JoinSessionMessage 加入会话消息
type JoinSessionMessage struct {
	SessionID string `json:"session_id"`
	StageURL  string `json:"stage_url,omitempty"` // 可选：创建新会话时需要
}

// SessionJoinedMessage 会话加入成功
type SessionJoinedMessage struct {
	SessionID    string   `json:"session_id"`
	UserLayer    string   `json:"user_layer"`
	Participants []string `json:"participants"`
	StageURL     string   `json:"stage_url"`
}

// ApplyDeltaMessage 应用 Delta 消息
type ApplyDeltaMessage struct {
	SessionID string     `json:"session_id"`
	Delta     *usd.Delta `json:"delta"`
}

// DeltaBroadcastMessage Delta 广播消息
type DeltaBroadcastMessage struct {
	SessionID string     `json:"session_id"`
	Delta     *usd.Delta `json:"delta"`
	Author    string     `json:"author"`
}

// AcquireLockMessage 获取锁消息
type AcquireLockMessage struct {
	SessionID string `json:"session_id"`
	PrimPath  string `json:"prim_path"`
	TTL       int    `json:"ttl"` // 秒
}

// ReleaseLockMessage 释放锁消息
type ReleaseLockMessage struct {
	SessionID string `json:"session_id"`
	PrimPath  string `json:"prim_path"`
}

// LockUpdateMessage 锁状态更新
type LockUpdateMessage struct {
	SessionID string `json:"session_id"`
	PrimPath  string `json:"prim_path"`
	Owner     string `json:"owner"`  // 空表示已释放
	Action    string `json:"action"` // "acquired" 或 "released"
}

// SessionUpdateMessage 会话状态更新
type SessionUpdateMessage struct {
	SessionID       string   `json:"session_id"`
	Participants    []string `json:"participants"`
	ActivePrimCount int      `json:"active_prim_count"`
}

// UserJoinedMessage 用户加入消息
type UserJoinedMessage struct {
	SessionID string `json:"session_id"`
	UserID    string `json:"user_id"`
}

// UserLeftMessage 用户离开消息
type UserLeftMessage struct {
	SessionID string `json:"session_id"`
	UserID    string `json:"user_id"`
}

// ErrorMessage 错误消息
type ErrorMessage struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// UndoMessage 撤销消息
type UndoMessage struct {
	SessionID string `json:"session_id"`
}

// RedoMessage 重做消息
type RedoMessage struct {
	SessionID      string    `json:"session_id"`
	DeltaTimestamp time.Time `json:"delta_timestamp"`
}

// NewMessage 创建消息
func NewMessage(msgType MessageType, data interface{}) (*Message, error) {
	dataJSON, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}

	return &Message{
		Type:      msgType,
		Timestamp: time.Now(),
		Data:      dataJSON,
	}, nil
}

// ParseData 解析消息数据
func (m *Message) ParseData(v interface{}) error {
	return json.Unmarshal(m.Data, v)
}
