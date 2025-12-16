package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/signal"
	"time"

	"github.com/gorilla/websocket"
	ws "github.com/vamotec/nebula/pkg/api/websocket"
	"github.com/vamotec/nebula/pkg/usd"
)

// 测试 WebSocket 客户端
func main() {
	interrupt := make(chan os.Signal, 1)
	signal.Notify(interrupt, os.Interrupt)

	serverURL := "ws://localhost:8080/ws"
	fmt.Printf("🔌 Connecting to WebSocket server: %s\n", serverURL)

	// 连接到 WebSocket
	conn, _, err := websocket.DefaultDialer.Dial(serverURL, nil)
	if err != nil {
		log.Fatal("连接失败:", err)
	}
	defer func() {
		if err := conn.Close(); err != nil {
			log.Println()
		}
	}()

	fmt.Println("✅ WebSocket connected!")
	fmt.Println()

	done := make(chan struct{})

	// 启动消息接收 goroutine
	go func() {
		defer close(done)
		for {
			_, message, err := conn.ReadMessage()
			if err != nil {
				log.Println("读取消息错误:", err)
				return
			}

			var msg ws.Message
			if err := json.Unmarshal(message, &msg); err != nil {
				log.Println("解析消息错误:", err)
				continue
			}

			handleReceivedMessage(&msg)
		}
	}()

	// ==================== 测试流程 ====================

	// 1. 认证
	fmt.Println("🔐 Step 1: Authentication")
	authMsg, _ := ws.NewMessage(ws.MessageTypeAuth, &ws.AuthMessage{
		UserID: "alice",
		Token:  "test-token",
	})
	sendMessage(conn, authMsg)
	time.Sleep(500 * time.Millisecond)

	// 2. 创建并加入会话
	fmt.Println("\n🚪 Step 2: Join Session")
	joinMsg, _ := ws.NewMessage(ws.MessageTypeJoinSession, &ws.JoinSessionMessage{
		StageURL: "omni://test-scene.usd",
	})
	joinMsg.RequestID = "join-1"
	sendMessage(conn, joinMsg)
	time.Sleep(1 * time.Second)

	// 等待接收 session_joined 消息，获取 sessionID
	sessionID := ""
	// 在实际应用中，应该从 handleReceivedMessage 中获取并保存 sessionID
	// 这里简化处理，假设我们知道 sessionID

	// 3. 获取锁
	fmt.Println("\n🔒 Step 3: Acquire Lock")
	lockMsg, _ := ws.NewMessage(ws.MessageTypeAcquireLock, &ws.AcquireLockMessage{
		SessionID: sessionID,
		PrimPath:  "/Robot/Arm",
		TTL:       30,
	})
	lockMsg.RequestID = "lock-1"
	sendMessage(conn, lockMsg)
	time.Sleep(500 * time.Millisecond)

	// 4. 应用 Delta
	fmt.Println("\n📝 Step 4: Apply Delta")
	deltaMsg, _ := ws.NewMessage(ws.MessageTypeApplyDelta, &ws.ApplyDeltaMessage{
		SessionID: sessionID,
		Delta: &usd.Delta{
			Changes: []usd.PrimChange{
				{
					PrimPath:  "/Robot/Arm",
					Operation: "Modify",
					Attributes: map[string]interface{}{
						"xformOp:translate": []float64{1.0, 2.0, 3.0},
						"xformOp:rotateXYZ": []float64{0, 45, 0},
					},
				},
			},
		},
	})
	deltaMsg.RequestID = "delta-1"
	sendMessage(conn, deltaMsg)
	time.Sleep(1 * time.Second)

	// 5. 心跳测试
	fmt.Println("\n💓 Step 5: Ping")
	pingMsg, _ := ws.NewMessage(ws.MessageTypePing, map[string]interface{}{
		"timestamp": time.Now(),
	})
	pingMsg.RequestID = "ping-1"
	sendMessage(conn, pingMsg)
	time.Sleep(500 * time.Millisecond)

	// 6. 释放锁
	fmt.Println("\n🔓 Step 6: Release Lock")
	unlockMsg, _ := ws.NewMessage(ws.MessageTypeReleaseLock, &ws.ReleaseLockMessage{
		SessionID: sessionID,
		PrimPath:  "/Robot/Arm",
	})
	unlockMsg.RequestID = "unlock-1"
	sendMessage(conn, unlockMsg)
	time.Sleep(500 * time.Millisecond)

	// 7. 离开会话
	fmt.Println("\n👋 Step 7: Leave Session")
	leaveMsg, _ := ws.NewMessage(ws.MessageTypeLeaveSession, map[string]interface{}{})
	leaveMsg.RequestID = "leave-1"
	sendMessage(conn, leaveMsg)
	time.Sleep(500 * time.Millisecond)

	fmt.Println("\n✨ Test completed! Press Ctrl+C to exit.")

	// 等待中断信号
	select {
	case <-done:
		return
	case <-interrupt:
		fmt.Println("\n⏹️  Interrupted, closing connection...")

		// 发送关闭消息
		err := conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""))
		if err != nil {
			log.Println("写入关闭消息错误:", err)
			return
		}

		select {
		case <-done:
		case <-time.After(time.Second):
		}
	}
}

// sendMessage 发送消息
func sendMessage(conn *websocket.Conn, msg *ws.Message) {
	data, err := json.Marshal(msg)
	if err != nil {
		log.Println("序列化消息错误:", err)
		return
	}

	err = conn.WriteMessage(websocket.TextMessage, data)
	if err != nil {
		log.Println("发送消息错误:", err)
		return
	}

	fmt.Printf("   📤 Sent: %s\n", msg.Type)
}

// handleReceivedMessage 处理接收到的消息
func handleReceivedMessage(msg *ws.Message) {
	fmt.Printf("   📥 Received: %s", msg.Type)

	switch msg.Type {
	case ws.MessageTypeAuthResult:
		var result ws.AuthResultMessage
		msg.ParseData(&result)
		if result.Success {
			fmt.Printf(" ✅ (User: %s)\n", result.UserID)
		} else {
			fmt.Printf(" ❌ (%s)\n", result.Message)
		}

	case ws.MessageTypeSessionJoined:
		var joined ws.SessionJoinedMessage
		msg.ParseData(&joined)
		fmt.Printf(" ✅ (Session: %s)\n", joined.SessionID)
		fmt.Printf("      User Layer: %s\n", joined.UserLayer)
		fmt.Printf("      Participants: %v\n", joined.Participants)

	case ws.MessageTypeDeltaBroadcast:
		var broadcast ws.DeltaBroadcastMessage
		msg.ParseData(&broadcast)
		fmt.Printf(" 📢 (Author: %s, Changes: %d)\n", broadcast.Author, len(broadcast.Delta.Changes))

	case ws.MessageTypeLockUpdate:
		var lockUpdate ws.LockUpdateMessage
		msg.ParseData(&lockUpdate)
		fmt.Printf(" 🔒 (%s by %s)\n", lockUpdate.Action, lockUpdate.Owner)

	case ws.MessageTypeUserJoined:
		var userJoined ws.UserJoinedMessage
		msg.ParseData(&userJoined)
		fmt.Printf(" 👋 (User %s joined)\n", userJoined.UserID)

	case ws.MessageTypeUserLeft:
		var userLeft ws.UserLeftMessage
		msg.ParseData(&userLeft)
		fmt.Printf(" 👋 (User %s left)\n", userLeft.UserID)

	case ws.MessageTypePong:
		fmt.Printf(" 💓\n")

	case ws.MessageTypeError:
		var errMsg ws.ErrorMessage
		msg.ParseData(&errMsg)
		fmt.Printf(" ❌ [%s] %s\n", errMsg.Code, errMsg.Message)

	case "success":
		var result map[string]interface{}
		msg.ParseData(&result)
		fmt.Printf(" ✅ %v\n", result["message"])

	default:
		fmt.Printf("\n")
	}
}
