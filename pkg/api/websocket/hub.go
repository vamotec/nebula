package websocket

import (
	"fmt"
	"sync"
	"time"

	"github.com/vamotec/nebula/pkg/auth"
	"github.com/vamotec/nebula/pkg/collab"
	"github.com/vamotec/nebula/pkg/metrics"
	"github.com/vamotec/nebula/pkg/usd"
	"go.uber.org/zap"
)

// Hub WebSocket 连接管理中心
type Hub struct {
	// 客户端连接
	clients map[string]*Client // clientID -> Client
	mu      sync.RWMutex

	// 会话相关
	sessions map[string]map[string]*Client // sessionID -> userID -> Client

	// 通道
	register      chan *Client
	unregister    chan *Client
	broadcast     chan *BroadcastMessage
	handleMessage chan *ClientMessage

	// 业务逻辑处理器
	collabEngine *collab.Engine

	// JWT 验证器
	jwtVerifier *auth.JWTVerifier

	// 日志
	logger *zap.Logger
}

// BroadcastMessage 广播消息
type BroadcastMessage struct {
	SessionID     string   // 目标会话 ID
	ExcludeUserID string   // 排除的用户 ID（如消息发送者）
	Message       *Message // 要广播的消息
}

// NewHub 创建新的 Hub
func NewHub(collabEngine *collab.Engine, jwtVerifier *auth.JWTVerifier, logger *zap.Logger) *Hub {
	return &Hub{
		clients:       make(map[string]*Client),
		sessions:      make(map[string]map[string]*Client),
		register:      make(chan *Client),
		unregister:    make(chan *Client),
		broadcast:     make(chan *BroadcastMessage, 256),
		handleMessage: make(chan *ClientMessage, 256),
		collabEngine:  collabEngine,
		jwtVerifier:   jwtVerifier,
		logger:        logger,
	}
}

// Run 运行 Hub
func (h *Hub) Run() {
	for {
		select {
		case client := <-h.register:
			h.registerClient(client)

		case client := <-h.unregister:
			h.unregisterClient(client)

		case broadcastMsg := <-h.broadcast:
			h.broadcastMessage(broadcastMsg)

		case clientMsg := <-h.handleMessage:
			h.handleClientMessage(clientMsg)
		}
	}
}

// registerClient 注册客户端
func (h *Hub) registerClient(client *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.clients[client.ID] = client
	metrics.ActiveConnections.Inc()

	h.logger.Info("client connected",
		zap.String("client_id", client.ID),
		zap.Int("total_clients", len(h.clients)),
	)
}

// unregisterClient 注销客户端
func (h *Hub) unregisterClient(client *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if _, exists := h.clients[client.ID]; !exists {
		return
	}

	// 从客户端列表移除
	delete(h.clients, client.ID)
	client.Close()
	metrics.ActiveConnections.Dec()

	// 从会话中移除
	sessionID := client.GetSessionID()
	userID := client.GetUserID()

	if sessionID != "" && userID != "" {
		if sessionClients, exists := h.sessions[sessionID]; exists {
			delete(sessionClients, userID)

			// 广播用户离开消息
			msg, _ := NewMessage(MessageTypeUserLeft, &UserLeftMessage{
				SessionID: sessionID,
				UserID:    userID,
			})
			h.broadcast <- &BroadcastMessage{
				SessionID:     sessionID,
				ExcludeUserID: userID,
				Message:       msg,
			}

			// 如果会话没有客户端了，清理会话
			if len(sessionClients) == 0 {
				delete(h.sessions, sessionID)
			}
		}
	}

	h.logger.Info("client disconnected",
		zap.String("client_id", client.ID),
		zap.String("user_id", userID),
		zap.String("session_id", sessionID),
		zap.Int("remaining_clients", len(h.clients)),
	)
}

// broadcastMessage 广播消息到会话
func (h *Hub) broadcastMessage(bm *BroadcastMessage) {
	h.mu.RLock()
	sessionClients, exists := h.sessions[bm.SessionID]
	h.mu.RUnlock()

	if !exists {
		return
	}

	sentCount := 0
	for userID, client := range sessionClients {
		if userID != bm.ExcludeUserID {
			client.Send(bm.Message)
			sentCount++
		}
	}

	h.logger.Debug("message broadcast",
		zap.String("session_id", bm.SessionID),
		zap.String("message_type", string(bm.Message.Type)),
		zap.Int("recipient_count", sentCount),
	)
}

// handleClientMessage 处理客户端消息
func (h *Hub) handleClientMessage(cm *ClientMessage) {
	client := cm.Client
	msg := cm.Message

	h.logger.Debug("handling client message",
		zap.String("client_id", client.ID),
		zap.String("message_type", string(msg.Type)),
	)

	switch msg.Type {
	case MessageTypeAuth:
		h.handleAuth(client, msg)
	case MessageTypeJoinSession:
		h.handleJoinSession(client, msg)
	case MessageTypeLeaveSession:
		h.handleLeaveSession(client, msg)
	case MessageTypeApplyDelta:
		h.handleApplyDelta(client, msg)
	case MessageTypeAcquireLock:
		h.handleAcquireLock(client, msg)
	case MessageTypeReleaseLock:
		h.handleReleaseLock(client, msg)
	case MessageTypePing:
		h.handlePing(client, msg)
	case MessageTypeUndo:
		h.handleUndo(client, msg)
	case MessageTypeRedo:
		h.handleRedo(client, msg)
	default:
		h.logger.Warn("unknown message type",
			zap.String("client_id", client.ID),
			zap.String("type", string(msg.Type)),
		)
		client.SendError("UNKNOWN_MESSAGE_TYPE", "Unknown message type")
	}
}

// handleAuth 处理认证
func (h *Hub) handleAuth(client *Client, msg *Message) {
	var authMsg AuthMessage
	if err := msg.ParseData(&authMsg); err != nil {
		client.SendError("INVALID_AUTH", "Invalid auth message")
		return
	}

	// 验证 JWT token
	if authMsg.Token == "" {
		client.SendError("AUTH_FAILED", "Token is required")
		h.logger.Warn("authentication failed: missing token",
			zap.String("client_id", client.ID),
		)
		return
	}

	// 使用 JWTVerifier 验证 token
	claims, err := h.jwtVerifier.VerifyToken(authMsg.Token)
	if err != nil {
		client.SendError("AUTH_FAILED", fmt.Sprintf("Invalid or expired token: %v", err))
		h.logger.Warn("authentication failed: invalid token",
			zap.String("client_id", client.ID),
			zap.Error(err),
		)
		return
	}

	// 设置用户信息到客户端
	client.SetUserID(claims.UserID)
	client.SetUserInfo(claims.ToUserInfo())

	// 发送认证成功消息
	resultMsg, _ := NewMessage(MessageTypeAuthResult, &AuthResultMessage{
		Success: true,
		UserID:  claims.UserID,
		Message: "Authentication successful",
	})
	resultMsg.RequestID = msg.RequestID
	client.Send(resultMsg)

	h.logger.Info("client authenticated via JWT",
		zap.String("client_id", client.ID),
		zap.String("user_id", claims.UserID),
		zap.Strings("roles", claims.Roles),
		zap.Int("projects", len(claims.Projects)),
	)
}

// handleJoinSession 处理加入会话
func (h *Hub) handleJoinSession(client *Client, msg *Message) {
	var joinMsg JoinSessionMessage
	if err := msg.ParseData(&joinMsg); err != nil {
		client.SendError("INVALID_JOIN", "Invalid join session message")
		return
	}

	userID := client.GetUserID()
	if userID == "" {
		client.SendError("NOT_AUTHENTICATED", "Please authenticate first")
		return
	}

	// 加入或创建会话
	sessionID := joinMsg.SessionID
	var session *collab.Session
	var err error

	if sessionID == "" && joinMsg.StageURL != "" {
		// 创建新会话
		session, err = h.collabEngine.CreateSession(joinMsg.StageURL, []string{userID})
		if err != nil {
			client.SendError("SESSION_CREATE_FAILED", fmt.Sprintf("Failed to create session: %v", err))
			return
		}
		sessionID = session.ID
	} else if sessionID != "" {
		// 加入现有会话
		session, err = h.collabEngine.GetSession(sessionID)
		if err != nil {
			client.SendError("SESSION_NOT_FOUND", fmt.Sprintf("Session not found: %v", err))
			return
		}

		// 加入会话
		_, err = h.collabEngine.JoinSession(sessionID, userID)
		if err != nil {
			client.SendError("JOIN_FAILED", fmt.Sprintf("Failed to join session: %v", err))
			return
		}
	} else {
		client.SendError("INVALID_JOIN", "Must provide session_id or stage_url")
		return
	}

	// 更新客户端会话信息
	client.SetSessionID(sessionID)

	// 添加到会话客户端列表
	h.mu.Lock()
	if _, exists := h.sessions[sessionID]; !exists {
		h.sessions[sessionID] = make(map[string]*Client)
	}
	h.sessions[sessionID][userID] = client
	h.mu.Unlock()

	// 发送加入成功消息
	participants := make([]string, 0, len(session.Participants))
	for uid := range session.Participants {
		participants = append(participants, uid)
	}

	joinedMsg, _ := NewMessage(MessageTypeSessionJoined, &SessionJoinedMessage{
		SessionID:    sessionID,
		UserLayer:    session.UserLayers[userID],
		Participants: participants,
		StageURL:     session.StageURL,
	})
	joinedMsg.RequestID = msg.RequestID
	client.Send(joinedMsg)

	// 广播用户加入消息
	userJoinedMsg, _ := NewMessage(MessageTypeUserJoined, &UserJoinedMessage{
		SessionID: sessionID,
		UserID:    userID,
	})
	h.broadcast <- &BroadcastMessage{
		SessionID:     sessionID,
		ExcludeUserID: userID,
		Message:       userJoinedMsg,
	}

	h.logger.Info("user joined session",
		zap.String("client_id", client.ID),
		zap.String("user_id", userID),
		zap.String("session_id", sessionID),
	)
}

// handleLeaveSession 处理离开会话
func (h *Hub) handleLeaveSession(client *Client, msg *Message) {
	sessionID := client.GetSessionID()
	userID := client.GetUserID()

	if sessionID == "" {
		client.SendError("NOT_IN_SESSION", "Not in any session")
		return
	}

	// 从会话中移除
	h.mu.Lock()
	if sessionClients, exists := h.sessions[sessionID]; exists {
		delete(sessionClients, userID)
		if len(sessionClients) == 0 {
			delete(h.sessions, sessionID)
		}
	}
	h.mu.Unlock()

	client.SetSessionID("")

	// 广播用户离开消息
	leftMsg, _ := NewMessage(MessageTypeUserLeft, &UserLeftMessage{
		SessionID: sessionID,
		UserID:    userID,
	})
	h.broadcast <- &BroadcastMessage{
		SessionID:     sessionID,
		ExcludeUserID: userID,
		Message:       leftMsg,
	}

	client.SendSuccess(msg.RequestID, map[string]interface{}{
		"message": "Left session successfully",
	})

	h.logger.Info("user left session",
		zap.String("client_id", client.ID),
		zap.String("user_id", userID),
		zap.String("session_id", sessionID),
	)
}

// handleApplyDelta 处理应用 Delta
func (h *Hub) handleApplyDelta(client *Client, msg *Message) {
	var deltaMsg ApplyDeltaMessage
	if err := msg.ParseData(&deltaMsg); err != nil {
		client.SendError("INVALID_DELTA", "Invalid delta message")
		return
	}

	userID := client.GetUserID()
	sessionID := client.GetSessionID()

	if sessionID == "" {
		client.SendError("NOT_IN_SESSION", "Not in any session")
		return
	}

	// 应用 Delta
	err := h.collabEngine.ApplyDelta(deltaMsg.SessionID, userID, deltaMsg.Delta)
	if err != nil {
		client.SendError("DELTA_FAILED", fmt.Sprintf("Failed to apply delta: %v", err))
		return
	}

	client.SendSuccess(msg.RequestID, map[string]interface{}{
		"message": "Delta applied successfully",
	})

	// Delta 广播会在 collab.Engine 中通过 Hub.BroadcastDelta 完成
}

// handleAcquireLock 处理获取锁
func (h *Hub) handleAcquireLock(client *Client, msg *Message) {
	var lockMsg AcquireLockMessage
	if err := msg.ParseData(&lockMsg); err != nil {
		client.SendError("INVALID_LOCK", "Invalid lock message")
		return
	}

	userID := client.GetUserID()
	session, err := h.collabEngine.GetSession(lockMsg.SessionID)
	if err != nil {
		client.SendError("SESSION_NOT_FOUND", fmt.Sprintf("Session not found: %v", err))
		return
	}

	// 获取锁
	ttl := time.Duration(lockMsg.TTL) * time.Second
	err = session.LockManager.AcquireLock(userID, lockMsg.PrimPath, ttl)
	if err != nil {
		client.SendError("LOCK_FAILED", fmt.Sprintf("Failed to acquire lock: %v", err))
		return
	}

	client.SendSuccess(msg.RequestID, map[string]interface{}{
		"message": "Lock acquired successfully",
	})

	// 广播锁状态更新
	lockUpdateMsg, _ := NewMessage(MessageTypeLockUpdate, &LockUpdateMessage{
		SessionID: lockMsg.SessionID,
		PrimPath:  lockMsg.PrimPath,
		Owner:     userID,
		Action:    "acquired",
	})
	h.broadcast <- &BroadcastMessage{
		SessionID:     lockMsg.SessionID,
		ExcludeUserID: userID,
		Message:       lockUpdateMsg,
	}
}

// handleReleaseLock 处理释放锁
func (h *Hub) handleReleaseLock(client *Client, msg *Message) {
	var lockMsg ReleaseLockMessage
	if err := msg.ParseData(&lockMsg); err != nil {
		client.SendError("INVALID_LOCK", "Invalid lock message")
		return
	}

	userID := client.GetUserID()
	session, err := h.collabEngine.GetSession(lockMsg.SessionID)
	if err != nil {
		client.SendError("SESSION_NOT_FOUND", fmt.Sprintf("Session not found: %v", err))
		return
	}

	// 释放锁
	err = session.LockManager.ReleaseLock(userID, lockMsg.PrimPath)
	if err != nil {
		client.SendError("UNLOCK_FAILED", fmt.Sprintf("Failed to release lock: %v", err))
		return
	}

	client.SendSuccess(msg.RequestID, map[string]interface{}{
		"message": "Lock released successfully",
	})

	// 广播锁状态更新
	lockUpdateMsg, _ := NewMessage(MessageTypeLockUpdate, &LockUpdateMessage{
		SessionID: lockMsg.SessionID,
		PrimPath:  lockMsg.PrimPath,
		Owner:     "",
		Action:    "released",
	})
	h.broadcast <- &BroadcastMessage{
		SessionID:     lockMsg.SessionID,
		ExcludeUserID: userID,
		Message:       lockUpdateMsg,
	}
}

// handlePing 处理心跳
func (h *Hub) handlePing(client *Client, msg *Message) {
	pongMsg, _ := NewMessage(MessageTypePong, map[string]interface{}{
		"timestamp": time.Now(),
	})
	pongMsg.RequestID = msg.RequestID
	client.Send(pongMsg)
}

// handleUndo 处理撤销
func (h *Hub) handleUndo(client *Client, msg *Message) {
	var undoMsg UndoMessage
	if err := msg.ParseData(&undoMsg); err != nil {
		client.SendError("INVALID_UNDO", "Invalid undo message")
		return
	}

	userID := client.GetUserID()
	err := h.collabEngine.Undo(undoMsg.SessionID, userID)
	if err != nil {
		client.SendError("UNDO_FAILED", fmt.Sprintf("Failed to undo: %v", err))
		return
	}

	client.SendSuccess(msg.RequestID, map[string]interface{}{
		"message": "Undo completed successfully",
	})
}

// handleRedo 处理重做
func (h *Hub) handleRedo(client *Client, msg *Message) {
	var redoMsg RedoMessage
	if err := msg.ParseData(&redoMsg); err != nil {
		client.SendError("INVALID_REDO", "Invalid redo message")
		return
	}

	userID := client.GetUserID()

	// 获取指定时间戳的 Delta 并重新应用
	delta, err := h.collabEngine.GetDeltaAt(redoMsg.SessionID, userID, redoMsg.DeltaTimestamp)
	if err != nil {
		client.SendError("REDO_FAILED", fmt.Sprintf("Failed to get delta: %v", err))
		return
	}

	err = h.collabEngine.ReplayDelta(redoMsg.SessionID, userID, delta)
	if err != nil {
		client.SendError("REDO_FAILED", fmt.Sprintf("Failed to redo: %v", err))
		return
	}

	client.SendSuccess(msg.RequestID, map[string]interface{}{
		"message": "Redo completed successfully",
	})
}

// BroadcastDelta 广播 Delta（由 collab.Engine 调用）
func (h *Hub) BroadcastDelta(sessionID, authorID string, delta *usd.Delta) {
	broadcastMsg, _ := NewMessage(MessageTypeDeltaBroadcast, &DeltaBroadcastMessage{
		SessionID: sessionID,
		Delta:     delta,
		Author:    authorID,
	})

	h.broadcast <- &BroadcastMessage{
		SessionID:     sessionID,
		ExcludeUserID: authorID,
		Message:       broadcastMsg,
	}
}

// GetClient 获取客户端
func (h *Hub) GetClient(clientID string) (*Client, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	client, exists := h.clients[clientID]
	return client, exists
}

// GetSessionClients 获取会话的所有客户端
func (h *Hub) GetSessionClients(sessionID string) map[string]*Client {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if clients, exists := h.sessions[sessionID]; exists {
		// 返回副本
		result := make(map[string]*Client)
		for k, v := range clients {
			result[k] = v
		}
		return result
	}
	return make(map[string]*Client)
}
