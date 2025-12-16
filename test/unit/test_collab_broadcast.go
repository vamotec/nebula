package main

import (
	"fmt"
	"time"

	"github.com/vamotec/nebula/pkg/collab"
	"github.com/vamotec/nebula/pkg/config"
	"github.com/vamotec/nebula/pkg/storage"
	"github.com/vamotec/nebula/pkg/usd"
	"go.uber.org/zap"
)

// 测试 Redis Pub/Sub 广播功能
func main() {
	// 初始化 logger
	logger, _ := zap.NewDevelopment()

	// 初始化 Redis
	redisClient, _ := storage.NewRedisClient(config.RedisConfig{
		Address:  "localhost:6379",
		Password: "",
		DB:       0,
	}, logger)

	// 初始化 MinIO (这里简化，实际需要配置)
	minioStorage, _ := storage.NewMinIOStorage(config.MinIOConfig{
		Endpoint:        "localhost:9000",
		AccessKeyID:     "minioadmin",
		SecretAccessKey: "minioadmin",
		Bucket:          "nebula-test",
		UseSSL:          false,
	}, logger)

	// 创建协作引擎
	engine := collab.NewEngine(minioStorage, redisClient, logger)

	// 创建会话
	session, err := engine.CreateSession("omni://robot_scene.usd", []string{"alice", "bob"})
	if err != nil {
		logger.Fatal("failed to create session", zap.Error(err))
	}

	fmt.Printf("✅ Session created: %s\n", session.ID)
	fmt.Println("✅ Redis Pub/Sub subscription started")
	fmt.Println()

	// 等待一下让订阅完全建立
	time.Sleep(500 * time.Millisecond)

	// Alice 获取锁
	err = session.LockManager.AcquireLock("alice", "/Robot/Arm", 30*time.Second)
	if err != nil {
		logger.Fatal("failed to acquire lock", zap.Error(err))
	}
	fmt.Println("✅ Alice acquired lock for /Robot/Arm")

	// Alice 应用 Delta
	delta := &usd.Delta{
		LayerPath: session.UserLayers["alice"],
		Changes: []usd.PrimChange{
			{
				PrimPath:  "/Robot/Arm/Joint1",
				Operation: "Modify",
				Attributes: map[string]interface{}{
					"xformOp:rotateXYZ": []float64{0, 45, 0},
					"physics:mass":      5.2,
				},
			},
		},
	}

	fmt.Println("\n📤 Alice is applying Delta...")
	err = engine.ApplyDelta(session.ID, "alice", delta)
	if err != nil {
		logger.Fatal("failed to apply delta", zap.Error(err))
	}

	fmt.Println("✅ Delta applied and broadcast via Redis Pub/Sub")
	fmt.Println("\n⏳ Waiting for broadcast to propagate...")

	// 等待广播传播
	time.Sleep(1 * time.Second)

	// 再应用一个 Delta
	delta2 := &usd.Delta{
		LayerPath: session.UserLayers["alice"],
		Changes: []usd.PrimChange{
			{
				PrimPath:  "/Robot/Arm/Joint2",
				Operation: "Add",
				Attributes: map[string]interface{}{
					"position": []float64{1.0, 2.0, 3.0},
				},
			},
		},
	}

	fmt.Println("\n📤 Alice is applying another Delta...")
	err = engine.ApplyDelta(session.ID, "alice", delta2)
	if err != nil {
		logger.Fatal("failed to apply delta", zap.Error(err))
	}

	fmt.Println("✅ Second Delta applied and broadcast")

	// 等待一下观察日志
	time.Sleep(2 * time.Second)

	// 关闭会话
	fmt.Println("\n🔒 Closing session...")
	if err := engine.CloseSession(session.ID); err != nil {
		logger.Fatal("failed to close session", zap.Error(err))
	}

	fmt.Println("✅ Session closed, subscription stopped")
	fmt.Println("\n✨ Test completed!")
}
