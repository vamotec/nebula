package websocket

import (
	"net/http"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"go.uber.org/zap"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	// 允许所有来源（生产环境应该设置具体的 Origin）
	CheckOrigin: func(r *http.Request) bool {
		return true
	},
}

// Handler WebSocket HTTP 处理器
type Handler struct {
	hub    *Hub
	logger *zap.Logger
}

// NewHandler 创建新的处理器
func NewHandler(hub *Hub, logger *zap.Logger) *Handler {
	return &Handler{
		hub:    hub,
		logger: logger,
	}
}

// ServeWS 处理 WebSocket 连接请求
func (h *Handler) ServeWS(w http.ResponseWriter, r *http.Request) {
	// 升级到 WebSocket 连接
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		h.logger.Error("failed to upgrade websocket",
			zap.Error(err),
		)
		return
	}

	// 创建客户端
	clientID := uuid.New().String()
	client := NewClient(clientID, conn, h.hub, h.logger)

	// 注册客户端
	h.hub.register <- client

	// 启动读写循环
	go client.WritePump()
	go client.ReadPump()

	h.logger.Info("websocket connection established",
		zap.String("client_id", clientID),
		zap.String("remote_addr", r.RemoteAddr),
	)
}
