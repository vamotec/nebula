package grpc

import (
	"github.com/vamotec/nebula/pkg/collab"
	"github.com/vamotec/nebula/pkg/sync"
	"go.uber.org/zap"
	"google.golang.org/grpc"

	pb "github.com/vamotec/nebula/pkg/api/grpc/pb/proto"
)

// RegisterCollabService 注册协同服务
func RegisterCollabService(
	server *grpc.Server,
	engine *collab.Engine,
	logger *zap.Logger,
) {
	pb.RegisterNebulaCollabServiceServer(server, &CollabServiceServer{
		engine: engine,
		logger: logger,
	})
}

type CollabServiceServer struct {
	pb.UnimplementedNebulaCollabServiceServer
	engine *collab.Engine
	logger *zap.Logger
}

// RegisterSyncService 注册同步服务
func RegisterSyncService(
	server *grpc.Server,
	manager *sync.Manager,
	logger *zap.Logger,
) {
	pb.RegisterNebulaSyncServiceServer(server, &SyncServiceServer{
		manager: manager,
		logger:  logger,
	})
}

type SyncServiceServer struct {
	pb.UnimplementedNebulaSyncServiceServer
	manager *sync.Manager
	logger  *zap.Logger
}
