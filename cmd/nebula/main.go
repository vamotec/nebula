package main

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/vamotec/nebula/pkg/api/grpc"
	httpapi "github.com/vamotec/nebula/pkg/api/http"
	websocket2 "github.com/vamotec/nebula/pkg/api/websocket"
	"github.com/vamotec/nebula/pkg/auth"
	"github.com/vamotec/nebula/pkg/collab"
	"github.com/vamotec/nebula/pkg/config"
	"github.com/vamotec/nebula/pkg/game"
	"github.com/vamotec/nebula/pkg/nucleus"
	"github.com/vamotec/nebula/pkg/storage"
	"github.com/vamotec/nebula/pkg/storage/database"
	"github.com/vamotec/nebula/pkg/sync"
	"go.uber.org/zap/zapcore"

	"go.uber.org/zap"
	grpclib "google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/reflection"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

func init() {
	// 编译时就会检查
	entries, err := migrationsFS.ReadDir("migrations")
	if err != nil {
		panic(fmt.Sprintf("Failed to read migrations: %v", err))
	}
	fmt.Printf("✅ Found %d migration files\n", len(entries))
	for _, e := range entries {
		fmt.Printf("  - %s\n", e.Name())
	}
}

func main() {
	// 初始化日志
	var logger *zap.Logger
	var err error

	if os.Getenv("ENV") == "production" {
		logger, err = zap.NewProduction()
	} else {
		developmentConfig := zap.NewDevelopmentConfig()
		developmentConfig.EncoderConfig.EncodeLevel = zapcore.CapitalColorLevelEncoder
		logger, err = developmentConfig.Build()
	}

	defer func() {
		if err := logger.Sync(); err != nil {
			// 通常只需要忽略，或者简单记录
			logger.Warn("failed to sync zap logger", zap.Error(err))
		}
	}()

	// 加载配置
	cfg, err := config.Load()
	if err != nil {
		logger.Fatal("failed to load config", zap.Error(err))
	}

	logger.Info("Starting Nebula server",
		zap.String("version", "v1.0.0"),
		zap.String("grpc_port", fmt.Sprintf("%d", cfg.Server.GRPCPort)),
		zap.String("http_port", fmt.Sprintf("%d", cfg.Server.HTTPPort)),
	)

	// 初始化存储层
	minioStorage, err := storage.NewMinIOStorage(cfg.MinIO, logger)
	if err != nil {
		logger.Fatal("failed to initialize MinIO storage", zap.Error(err))
	}

	db, err := database.NewDatabase(cfg.Database, logger)
	if err != nil {
		logger.Fatal("failed to initialize database", zap.Error(err))
	}
	defer func() {
		if err := db.Close(); err != nil {
			logger.Warn("failed to close database", zap.Error(err))
		}
	}()

	// 运行迁移
	if err := db.RunMigrations(migrationsFS); err != nil {
		logger.Fatal("Failed to run migrations", zap.Error(err))
	}

	redisClient, err := storage.NewRedisClient(cfg.Redis, logger)
	if err != nil {
		logger.Fatal("failed to initialize Redis", zap.Error(err))
	}
	defer func() {
		if err := redisClient.Close(); err != nil {
			logger.Warn("failed to close Redis", zap.Error(err))
		}
	}()

	// 初始化 JWT 认证和权限管理
	jwtVerifier := auth.NewJWTVerifier(cfg.JWT.Secret, cfg.JWT.Issuer, cfg.JWT.Audience)
	permissionChecker := auth.NewPermissionChecker()
	logger.Info("JWT authentication initialized",
		zap.String("issuer", cfg.JWT.Issuer),
		zap.String("audience", cfg.JWT.Audience),
	)

	// 初始化业务层
	collabEngine := collab.NewEngine(minioStorage, redisClient, logger)
	nucleusAdapter := nucleus.NewAdapter(minioStorage, collabEngine, logger)
	syncManager := sync.NewManager(cfg.Sync, minioStorage, db, logger)
	saveGameService := game.NewSaveGameService(minioStorage, db)

	// 初始化 WebSocket Hub（传入 JWT 验证器）
	wsHub := websocket2.NewHub(collabEngine, jwtVerifier, logger)
	collabEngine.SetWebSocketHub(wsHub)

	// 启动 WebSocket Hub
	go wsHub.Run()
	logger.Info("WebSocket Hub started")

	// 创建 gRPC 服务器（带 JWT 拦截器）
	grpcServer := grpclib.NewServer(
		grpclib.KeepaliveParams(keepalive.ServerParameters{
			Time:    60 * time.Second,
			Timeout: 10 * time.Second,
		}),
		grpclib.MaxRecvMsgSize(100*1024*1024), // 100MB
		grpclib.MaxSendMsgSize(100*1024*1024),
		// 添加 JWT 拦截器
		grpclib.ChainUnaryInterceptor(
			grpc.JWTUnaryInterceptor(jwtVerifier, logger),
		),
		grpclib.ChainStreamInterceptor(
			grpc.JWTStreamInterceptor(jwtVerifier, logger),
		),
	)
	logger.Info("gRPC server configured with JWT interceptors")

	// 注册 gRPC 服务（仅供 Neuro 等微服务调用）
	grpc.RegisterFileService(grpcServer, minioStorage, db, logger)
	grpc.RegisterCollabService(grpcServer, collabEngine, logger)
	grpc.RegisterSyncService(grpcServer, syncManager, logger)

	// 注册健康检查
	healthServer := health.NewServer()
	healthpb.RegisterHealthServer(grpcServer, healthServer)
	healthServer.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)

	// 注册反射服务（用于 grpc url 调试）
	reflection.Register(grpcServer)

	// 启动 gRPC 服务器
	grpcListener, err := net.Listen("tcp", fmt.Sprintf(":%d", cfg.Server.GRPCPort))
	if err != nil {
		logger.Fatal("failed to listen gRPC port", zap.Error(err))
	}

	go func() {
		logger.Info("gRPC server listening", zap.Int("port", cfg.Server.GRPCPort))
		if err := grpcServer.Serve(grpcListener); err != nil {
			logger.Fatal("gRPC server failed", zap.Error(err))
		}
	}()

	saveGameHandlers := httpapi.NewSaveGameHandlers(saveGameService)
	wsHandler := websocket2.NewHandler(wsHub, logger)
	nucleusHandler := httpapi.NewNucleusHandler(nucleusAdapter, collabEngine, minioStorage, db, permissionChecker, logger)
	router := setupRouter(
		logger,
		minioStorage,
		db,
		saveGameHandlers,
		wsHandler,
		nucleusHandler,
		jwtVerifier,
	)

	httpServer := &http.Server{
		Addr:    fmt.Sprintf(":%d", cfg.Server.HTTPPort),
		Handler: router,
	}

	// 启动 HTTP 服务器
	go func() {
		logger.Info("HTTP server listening", zap.Int("port", cfg.Server.HTTPPort))
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Fatal("HTTP server failed", zap.Error(err))
		}
	}()

	// 优雅关闭
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	logger.Info("Shutting down server...")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// 停止接收新请求
	grpcServer.GracefulStop()
	if err := httpServer.Shutdown(ctx); err != nil {
		logger.Error("HTTP server shutdown failed", zap.Error(err))
	}

	logger.Info("Server stopped")
}

func setupRouter(
	logger *zap.Logger,
	storage *storage.MinIOStorage,
	db *database.Database,
	saveGameHandlers *httpapi.SaveGameHandlers,
	wsHandler *websocket2.Handler,
	nucleusHandler *httpapi.NucleusHandler,
	jwtVerifier *auth.JWTVerifier,
) *chi.Mux {
	r := chi.NewRouter()

	// 全局中间件
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   []string{"*"},
		AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type", "X-Device-ID"},
		AllowCredentials: false,
		MaxAge:           300,
	}))

	// 健康检查和监控
	r.Get("/health", healthCheckHandler)
	r.Get("/ready", readyCheckHandler(storage, db))
	r.Get("/metrics", metricsHandler)

	// WebSocket
	r.Get("/ws", wsHandler.ServeWS)
	logger.Info("WebSocket endpoint registered", zap.String("path", "/ws"))

	// Nucleus API（需要 JWT 认证）
	r.Route("/omni", func(r chi.Router) {
		// Nucleus 特定的中间件
		r.Use(httpapi.ChiJWTAuthMiddleware(jwtVerifier, logger))

		// 挂载 Nucleus handler
		r.Mount("/", nucleusHandler)
	})
	logger.Info("HTTP Nucleus API registered with JWT authentication", zap.String("path", "/omni/*"))

	// API 路由
	r.Route("/games", func(r chi.Router) {
		// 存档管理
		saveGameHandlers.SetupRoutes(r)

		// 未来可以添加更多 API
		// r.Route("/files", func(r chi.Router) { ... })
		// r.Route("/projects", func(r chi.Router) { ... })
	})

	return r
}

func healthCheckHandler(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("OK"))
}

func readyCheckHandler(minioStorage *storage.MinIOStorage, db *database.Database) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// 检查 MinIO 连接
		if err := minioStorage.Ping(); err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(fmt.Sprintf("MinIO not ready: %v", err)))
			return
		}

		// 检查数据库连接
		if err := db.Ping(); err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(fmt.Sprintf("Database not ready: %v", err)))
			return
		}

		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("Ready"))
	}
}

func metricsHandler(w http.ResponseWriter, r *http.Request) {
	// Prometheus metrics endpoint
	promhttp.Handler().ServeHTTP(w, r)
}
