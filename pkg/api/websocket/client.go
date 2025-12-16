package websocket

import (
	"encoding/json"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/vamotec/nebula/pkg/auth"
	"go.uber.org/zap"
)

const (
	// WriteWait 写入超时
	WriteWait = 10 * time.Second

	// PongWait Pong 等待时间
	PongWait = 60 * time.Second

	// PingPeriod 发送 Ping 的周期（必须小于 PongWait）
	PingPeriod = (PongWait * 9) / 10

	// MaxMessageSize 最大消息大小
	MaxMessageSize = 512 * 1024 // 512KB
)

// Client WebSocket 客户端连接
type Client struct {
	ID        string
	UserID    string
	UserInfo  *auth.UserInfo
	SessionID string
	conn      *websocket.Conn
	hub       *Hub
	send      chan *Message
	logger    *zap.Logger
	mu        sync.RWMutex
}

// NewClient 创建新客户端
func NewClient(id string, conn *websocket.Conn, hub *Hub, logger *zap.Logger) *Client {
	return &Client{
		ID:     id,
		conn:   conn,
		hub:    hub,
		send:   make(chan *Message, 256),
		logger: logger,
	}
}

// ReadPump 读取消息循环
func (c *Client) ReadPump() {
	defer func() {
		c.hub.unregister <- c
		c.conn.Close()
	}()

	c.conn.SetReadDeadline(time.Now().Add(PongWait))
	c.conn.SetReadLimit(MaxMessageSize)
	c.conn.SetPongHandler(func(string) error {
		c.conn.SetReadDeadline(time.Now().Add(PongWait))
		return nil
	})

	for {
		_, messageData, err := c.conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
				c.logger.Error("websocket read error",
					zap.String("client_id", c.ID),
					zap.Error(err),
				)
			}
			break
		}

		// 解析消息
		var msg Message
		if err := json.Unmarshal(messageData, &msg); err != nil {
			c.logger.Error("failed to unmarshal message",
				zap.String("client_id", c.ID),
				zap.Error(err),
			)
			c.SendError("PARSE_ERROR", "Failed to parse message")
			continue
		}

		// 处理消息
		c.hub.handleMessage <- &ClientMessage{
			Client:  c,
			Message: &msg,
		}
	}
}

// WritePump 写入消息循环
func (c *Client) WritePump() {
	ticker := time.NewTicker(PingPeriod)
	defer func() {
		ticker.Stop()
		c.conn.Close()
	}()

	for {
		select {
		case message, ok := <-c.send:
			c.conn.SetWriteDeadline(time.Now().Add(WriteWait))
			if !ok {
				// Hub 关闭了发送通道
				c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}

			// 序列化消息
			data, err := json.Marshal(message)
			if err != nil {
				c.logger.Error("failed to marshal message",
					zap.String("client_id", c.ID),
					zap.Error(err),
				)
				continue
			}

			// 发送消息
			if err := c.conn.WriteMessage(websocket.TextMessage, data); err != nil {
				c.logger.Error("failed to write message",
					zap.String("client_id", c.ID),
					zap.Error(err),
				)
				return
			}

			c.logger.Debug("message sent",
				zap.String("client_id", c.ID),
				zap.String("type", string(message.Type)),
			)

		case <-ticker.C:
			c.conn.SetWriteDeadline(time.Now().Add(WriteWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

// Send 发送消息到客户端
func (c *Client) Send(msg *Message) {
	select {
	case c.send <- msg:
	default:
		c.logger.Warn("client send buffer full, dropping message",
			zap.String("client_id", c.ID),
			zap.String("message_type", string(msg.Type)),
		)
	}
}

// SendError 发送错误消息
func (c *Client) SendError(code, message string) {
	msg, _ := NewMessage(MessageTypeError, &ErrorMessage{
		Code:    code,
		Message: message,
	})
	c.Send(msg)
}

// SendSuccess 发送通用成功响应
func (c *Client) SendSuccess(requestID string, data interface{}) {
	msg, _ := NewMessage(MessageType("success"), data)
	msg.RequestID = requestID
	c.Send(msg)
}

// Close 关闭客户端连接
func (c *Client) Close() {
	close(c.send)
}

// GetUserID 获取用户 ID
func (c *Client) GetUserID() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.UserID
}

// SetUserID 设置用户 ID
func (c *Client) SetUserID(userID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.UserID = userID
}

// GetSessionID 获取会话 ID
func (c *Client) GetSessionID() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.SessionID
}

// SetSessionID 设置会话 ID
func (c *Client) SetSessionID(sessionID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.SessionID = sessionID
}

// GetUserInfo 获取用户信息
func (c *Client) GetUserInfo() *auth.UserInfo {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.UserInfo
}

// SetUserInfo 设置用户信息
func (c *Client) SetUserInfo(userInfo *auth.UserInfo) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.UserInfo = userInfo
}

// ClientMessage 客户端消息（包含客户端引用）
type ClientMessage struct {
	Client  *Client
	Message *Message
}
