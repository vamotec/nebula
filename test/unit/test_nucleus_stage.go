package main

import (
	"bytes"
	"context"
	"fmt"

	"github.com/vamotec/nebula/pkg/collab"
	"github.com/vamotec/nebula/pkg/config"
	"github.com/vamotec/nebula/pkg/nucleus"
	"github.com/vamotec/nebula/pkg/storage"
	"go.uber.org/zap"
)

// 测试 Nucleus Adapter 的 OpenStage 功能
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
	collabEngine := collab.NewEngine(minioStorage, redisClient, logger)

	// 创建 Nucleus 适配器
	adapter := nucleus.NewAdapter(minioStorage, collabEngine, logger)

	fmt.Println("🚀 Testing Nucleus Adapter - OpenStage")
	fmt.Println()

	// 步骤1: 准备一个测试 USD 文件
	testUSDContent := `#usda 1.0
(
    defaultPrim = "Robot"
    metersPerUnit = 1
    upAxis = "Y"
)

def Xform "Robot" (
    kind = "component"
)
{
    def Xform "Arm"
    {
        def Sphere "Joint1"
        {
            double radius = 0.1
            custom double3 xformOp:rotateXYZ = (0, 0, 0)
            uniform token[] xformOpOrder = ["xformOp:rotateXYZ"]
        }
    }
}
`

	// 上传测试文件到 MinIO
	ctx := context.Background()
	testPath := "/projects/test-robot/scene.usd"
	_, err = minioStorage.UploadFile(
		ctx,
		testPath,
		bytes.NewReader([]byte(testUSDContent)),
		int64(len(testUSDContent)),
		"application/x-usd",
	)
	if err != nil {
		logger.Fatal("failed to upload test USD file", zap.Error(err))
	}

	fmt.Printf("✅ Uploaded test USD file to: %s\n", testPath)
	fmt.Println()

	// 步骤2: 使用 omni:// URL 打开 Stage
	omniURL := "omni://nebula-server/projects/test-robot/scene.usd"
	userID := "alice"

	fmt.Printf("📂 Opening USD Stage...\n")
	fmt.Printf("   URL: %s\n", omniURL)
	fmt.Printf("   User: %s\n", userID)
	fmt.Println()

	stageInfo, err := adapter.OpenStage(omniURL, userID)
	if err != nil {
		logger.Fatal("failed to open stage", zap.Error(err))
	}

	// 步骤3: 显示 Stage 信息
	fmt.Println("✅ Stage opened successfully!")
	fmt.Println()
	fmt.Println("📋 Stage Information:")
	fmt.Printf("   Stage ID:      %s\n", stageInfo.StageID)
	fmt.Printf("   Root Layer:    %s\n", stageInfo.RootLayer)
	fmt.Printf("   Session ID:    %s\n", stageInfo.SessionID)
	fmt.Printf("   User Layer:    %s\n", stageInfo.UserLayer)
	fmt.Printf("   Dependencies:  %d items\n", len(stageInfo.Dependencies))
	if len(stageInfo.Dependencies) > 0 {
		for i, dep := range stageInfo.Dependencies {
			fmt.Printf("      [%d] %s\n", i+1, dep)
		}
	}
	fmt.Println()

	// 步骤4: 验证协同会话已创建
	session, err := collabEngine.GetSession(stageInfo.SessionID)
	if err != nil {
		logger.Fatal("failed to get session", zap.Error(err))
	}

	fmt.Println("🤝 Collaboration Session Details:")
	fmt.Printf("   Session ID:    %s\n", session.ID)
	fmt.Printf("   Stage URL:     %s\n", session.StageURL)
	fmt.Printf("   Participants:  %d\n", len(session.Participants))
	for uid := range session.Participants {
		fmt.Printf("      - %s (Layer: %s)\n", uid, session.UserLayers[uid])
	}
	fmt.Println()

	// 步骤5: 用户可以开始编辑
	fmt.Println("🎨 User can now start editing:")
	fmt.Printf("   User '%s' can apply Deltas to Layer: %s\n", userID, stageInfo.UserLayer)
	fmt.Println()

	// 清理
	fmt.Println("🧹 Cleaning up...")
	if err := collabEngine.CloseSession(stageInfo.SessionID); err != nil {
		logger.Fatal("failed to close session", zap.Error(err))
	}
	fmt.Println("✅ Session closed")
	fmt.Println()
	fmt.Println("✨ Test completed!")
}
