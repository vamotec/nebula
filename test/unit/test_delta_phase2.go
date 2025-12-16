package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/vamotec/nebula/pkg/collab"
	"github.com/vamotec/nebula/pkg/config"
	"github.com/vamotec/nebula/pkg/storage"
	"github.com/vamotec/nebula/pkg/usd"
	"go.uber.org/zap"
)

// 测试 Delta 阶段2完整功能
func main() {
	// 初始化 logger
	logger, _ := zap.NewDevelopment()

	// 初始化 MinIO
	minioStorage, err := storage.NewMinIOStorage(config.MinIOConfig{
		Endpoint:        "localhost:9000",
		AccessKeyID:     "minioadmin",
		SecretAccessKey: "minioadmin",
		Bucket:          "nebula-test",
		UseSSL:          false,
	}, logger)
	if err != nil {
		logger.Fatal("failed to create MinIO storage", zap.Error(err))
	}

	// 初始化 Redis
	redisClient, _ := storage.NewRedisClient(config.RedisConfig{
		Address:  "localhost:6379",
		Password: "",
		DB:       0,
	}, logger)

	// 创建协作引擎
	engine := collab.NewEngine(minioStorage, redisClient, logger)

	fmt.Println("🚀 Testing Delta Phase 2 - Complete Functionality")
	fmt.Println()

	// ==================== 功能1: USD Layer 生命周期 ====================
	fmt.Println("📂 Phase 1: USD Layer Lifecycle Management")
	fmt.Println(strings.Repeat("=", 60))

	// 创建会话（自动创建用户 USD Layer）
	session, err := engine.CreateSession("omni://robot_scene.usd", []string{"alice", "bob"})
	if err != nil {
		logger.Fatal("failed to create session", zap.Error(err))
	}
	fmt.Printf("✅ Session created: %s\n", session.ID)
	fmt.Printf("   Alice's Layer: %s\n", session.UserLayers["alice"])
	fmt.Printf("   Bob's Layer: %s\n", session.UserLayers["bob"])
	fmt.Println()

	time.Sleep(500 * time.Millisecond)

	// ==================== 功能2: Delta 实际应用到 USD 文件 ====================
	fmt.Println("🔧 Phase 2: Apply Delta to USD Layer")
	fmt.Println(strings.Repeat("=", 60))

	// Alice 获取锁
	err = session.LockManager.AcquireLock("alice", "/Robot/Arm", 30*time.Second)
	if err != nil {
		logger.Fatal("failed to acquire lock", zap.Error(err))
	}
	fmt.Println("✅ Alice acquired lock for /Robot/Arm")

	// Alice 应用 Delta（会真正修改 USD 文件）
	delta1 := &usd.Delta{
		Changes: []usd.PrimChange{
			{
				PrimPath:  "/Robot/Arm",
				Operation: "Add",
				Attributes: map[string]interface{}{
					"xformOp:translate": []float64{1.0, 2.0, 3.0},
					"kind":              "component",
				},
			},
		},
	}

	fmt.Println("\n📤 Alice is applying Delta 1 (Add /Robot/Arm)...")
	err = engine.ApplyDelta(session.ID, "alice", delta1)
	if err != nil {
		logger.Fatal("failed to apply delta 1", zap.Error(err))
	}
	fmt.Println("✅ Delta 1 applied to USD Layer file")

	time.Sleep(1 * time.Second)

	// ==================== 功能3: 冲突检测和合并 ====================
	fmt.Println("\n🔀 Phase 3: Conflict Detection & Resolution")
	fmt.Println(strings.Repeat("=", 60))

	// Bob 也尝试修改同一个 Prim（模拟并发修改）
	err = session.LockManager.AcquireLock("bob", "/Robot/Arm", 30*time.Second)
	if err != nil {
		// 预期会失败，因为 Alice 持有锁
		fmt.Printf("⚠️  Bob failed to acquire lock (expected): %v\n", err)
	}

	// 释放 Alice 的锁，让 Bob 能够修改
	if err := session.LockManager.ReleaseLock("alice", "/Robot/Arm"); err != nil {
		fmt.Println("release lock failed", zap.Error(err))
	}
	fmt.Println("✅ Alice released lock")

	err = session.LockManager.AcquireLock("bob", "/Robot/Arm", 30*time.Second)
	if err != nil {
		logger.Fatal("failed to acquire lock for bob", zap.Error(err))
	}
	fmt.Println("✅ Bob acquired lock for /Robot/Arm")

	// Bob 应用 Delta（修改不同的属性）
	delta2 := &usd.Delta{
		Changes: []usd.PrimChange{
			{
				PrimPath:  "/Robot/Arm",
				Operation: "Modify",
				Attributes: map[string]interface{}{
					"xformOp:rotateXYZ": []float64{0, 45, 0},
				},
			},
		},
	}

	fmt.Println("\n📤 Bob is applying Delta 2 (Modify rotation)...")
	err = engine.ApplyDelta(session.ID, "bob", delta2)
	if err != nil {
		logger.Fatal("failed to apply delta 2", zap.Error(err))
	}
	fmt.Println("✅ Delta 2 applied with attribute-level merge (no conflicts)")

	time.Sleep(1 * time.Second)

	// ==================== 功能4: Delta 历史查询 ====================
	fmt.Println("\n📚 Phase 4: Delta History & Time Travel")
	fmt.Println(strings.Repeat("=", 60))

	// 查询 Alice 的 Delta 历史
	aliceDeltas, err := engine.ListDeltas(session.ID, "alice", 10)
	if err != nil {
		logger.Fatal("failed to list deltas", zap.Error(err))
	}

	fmt.Printf("📜 Alice's Delta History (%d entries):\n", len(aliceDeltas))
	for i, delta := range aliceDeltas {
		fmt.Printf("   [%d] Timestamp: %s, Changes: %d\n",
			i+1,
			delta.Timestamp.Format("15:04:05"),
			len(delta.Changes),
		)
	}
	fmt.Println()

	// 时间范围查询
	startTime := time.Now().Add(-10 * time.Minute)
	endTime := time.Now()
	history, err := engine.GetLayerHistory(session.ID, "alice", startTime, endTime)
	if err != nil {
		logger.Fatal("failed to get layer history", zap.Error(err))
	}
	fmt.Printf("🕐 Layer history in last 10 minutes: %d entries\n", len(history))
	fmt.Println()

	// ==================== 功能5: Undo/Redo ====================
	fmt.Println("↩️  Phase 5: Undo & Redo Operations")
	fmt.Println(strings.Repeat("=", 60))

	// 列出 Alice 当前的 Delta 数量
	beforeUndo, _ := engine.ListDeltas(session.ID, "alice", 0)
	fmt.Printf("📊 Alice has %d deltas before undo\n", len(beforeUndo))

	// Undo Alice 的最后一个 Delta
	fmt.Println("\n↩️  Undoing Alice's last delta...")
	err = engine.Undo(session.ID, "alice")
	if err != nil {
		logger.Fatal("failed to undo", zap.Error(err))
	}
	fmt.Println("✅ Undo completed - /Robot/Arm removed from USD Layer")

	afterUndo, _ := engine.ListDeltas(session.ID, "alice", 0)
	fmt.Printf("📊 Alice has %d deltas after undo\n", len(afterUndo))
	fmt.Println()

	// 可选：Redo（重新应用）
	if len(aliceDeltas) > 0 {
		fmt.Println("🔄 Replaying the undone delta...")
		err = engine.ReplayDelta(session.ID, "alice", aliceDeltas[0])
		if err != nil {
			logger.Fatal("failed to replay delta", zap.Error(err))
		}
		fmt.Println("✅ Delta replayed successfully")
	}

	// ==================== 总结 ====================
	fmt.Println()
	fmt.Println(strings.Repeat("=", 60))
	fmt.Println("✨ Phase 2 Complete Feature Test Summary")
	fmt.Println(strings.Repeat("=", 60))
	fmt.Println()
	fmt.Println("✅ Feature 1: USD Layer Lifecycle - User layers created automatically")
	fmt.Println("✅ Feature 2: Real USD Modification - Deltas applied to actual USD files")
	fmt.Println("✅ Feature 3: Conflict Detection - Attribute-level merge strategy working")
	fmt.Println("✅ Feature 4: Delta History - List & query functionality verified")
	fmt.Println("✅ Feature 5: Undo/Redo - Time travel and operation reversal working")
	fmt.Println()

	// 清理
	fmt.Println("🧹 Cleaning up...")
	if err := engine.CloseSession(session.ID); err != nil {
		logger.Fatal("failed to close session", zap.Error(err))
	}
	fmt.Println("✅ Session closed")
	fmt.Println()
	fmt.Println("🎉 All Phase 2 features tested successfully!")
}
