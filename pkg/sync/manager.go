package sync

import (
	"context"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/klauspost/compress/zstd"
	pb "github.com/vamotec/nebula/pkg/api/grpc/pb/proto"
	"github.com/vamotec/nebula/pkg/config"
	"github.com/vamotec/nebula/pkg/metrics"
	"github.com/vamotec/nebula/pkg/storage"
	"github.com/vamotec/nebula/pkg/storage/database"
	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/keepalive"
)

// Manager 跨中心同步管理器
type Manager struct {
	centerID  string
	storage   *storage.MinIOStorage
	database  *database.Database
	peers     map[string]*PeerClient
	syncQueue chan Task
	logger    *zap.Logger
	wg        sync.WaitGroup
}

// NewManager 创建同步管理器
func NewManager(
	cfg config.SyncConfig,
	storage *storage.MinIOStorage,
	db *database.Database,
	logger *zap.Logger,
) *Manager {
	manager := &Manager{
		centerID:  cfg.CenterID,
		storage:   storage,
		database:  db,
		peers:     make(map[string]*PeerClient),
		syncQueue: make(chan Task, 1000),
		logger:    logger,
	}

	// 初始化 peer 客户端
	for _, peerCfg := range cfg.Peers {
		if peerCfg.Enabled {
			client := NewPeerClient(peerCfg.Endpoint, logger)
			manager.peers[peerCfg.ID] = client
		}
	}

	// 启动同步工作线程
	for i := 0; i < cfg.Workers; i++ {
		manager.wg.Add(1)
		go manager.syncWorker()
	}

	logger.Info("sync manager initialized",
		zap.String("center_id", cfg.CenterID),
		zap.Int("peers", len(manager.peers)),
		zap.Int("workers", cfg.Workers),
	)

	return manager
}

// SyncFile 同步文件
func (m *Manager) SyncFile(ctx context.Context, fileID string, targetCenterID string) error {
	startTime := time.Now()
	m.logger.Info("syncing file",
		zap.String("file_id", fileID),
		zap.String("target", targetCenterID),
	)

	peer, exists := m.peers[targetCenterID]
	if !exists {
		metrics.SyncOperations.WithLabelValues("sync_file", "error").Inc()
		return fmt.Errorf("peer not found: %s", targetCenterID)
	}

	// 检查 peer 连接状态
	if !peer.IsConnected() {
		metrics.SyncOperations.WithLabelValues("sync_file", "error").Inc()
		return fmt.Errorf("peer not connected: %s", targetCenterID)
	}

	// 1. 获取本地文件元数据
	metadata, err := m.database.GetFileMetadata(fileID)
	if err != nil {
		m.logger.Error("failed to get file metadata", zap.Error(err))
		metrics.SyncOperations.WithLabelValues("sync_file", "error").Inc()
		return fmt.Errorf("file not found: %w", err)
	}

	// 2. 检查远程版本（避免重复传输）
	remoteVersion, err := peer.GetFileVersion(ctx, fileID)
	if err == nil && remoteVersion != nil {
		// 如果远程版本不低于本地版本，跳过同步
		if remoteVersion.Version >= int32(metadata.Version) {
			m.logger.Info("remote version is up to date, skipping sync",
				zap.String("file_id", fileID),
				zap.Int("local_version", metadata.Version),
				zap.Int32("remote_version", remoteVersion.Version),
			)
			metrics.SyncOperations.WithLabelValues("sync_file", "skipped").Inc()
			return nil
		}
	}

	// 3. 从 MinIO 读取文件
	object, err := m.storage.DownloadFile(ctx, metadata.Path, "")
	if err != nil {
		m.logger.Error("failed to download file from storage", zap.Error(err))
		metrics.SyncOperations.WithLabelValues("sync_file", "error").Inc()
		return fmt.Errorf("failed to read file: %w", err)
	}
	defer func() {
		if err := object.Close(); err != nil {
			m.logger.Error("failed to close file", zap.Error(err))
		}
	}()

	// 4. 使用压缩流式传输
	if err := peer.SyncFile(ctx, fileID, m.centerID, metadata, object, true); err != nil {
		m.logger.Error("failed to sync file to peer",
			zap.String("file_id", fileID),
			zap.String("target", targetCenterID),
			zap.Error(err))
		metrics.SyncOperations.WithLabelValues("sync_file", "error").Inc()
		return fmt.Errorf("failed to sync file: %w", err)
	}

	duration := time.Since(startTime)
	m.logger.Info("file synced successfully",
		zap.String("file_id", fileID),
		zap.String("target", targetCenterID),
		zap.Duration("duration", duration),
		zap.Int64("size", metadata.Size),
	)
	metrics.SyncOperations.WithLabelValues("sync_file", "success").Inc()

	return nil
}

// QueueSync 加入同步队列
func (m *Manager) QueueSync(task Task) {
	m.syncQueue <- task
}

// syncWorker 同步工作线程
func (m *Manager) syncWorker() {
	defer m.wg.Done()

	for task := range m.syncQueue {
		if err := m.SyncFile(context.Background(), task.FileID, task.TargetCenter); err != nil {
			m.logger.Error("sync failed",
				zap.String("file_id", task.FileID),
				zap.String("target", task.TargetCenter),
				zap.Int("retry_count", task.RetryCount),
				zap.Error(err),
			)

			// 实现带指数退避的重试逻辑
			if task.RetryCount < MaxRetries {
				task.RetryCount++

				// 计算退避延迟：baseDelay * 2^retryCount
				delay := RetryBaseDelay * time.Duration(1<<uint(task.RetryCount-1))

				m.logger.Info("scheduling retry",
					zap.String("file_id", task.FileID),
					zap.Int("retry_count", task.RetryCount),
					zap.Duration("delay", delay),
				)

				// 延迟后重新加入队列
				go func(t Task, d time.Duration) {
					time.Sleep(d)
					m.syncQueue <- t
				}(task, delay)

				metrics.SyncOperations.WithLabelValues("retry", "scheduled").Inc()
			} else {
				m.logger.Error("sync failed after max retries",
					zap.String("file_id", task.FileID),
					zap.String("target", task.TargetCenter),
					zap.Int("max_retries", MaxRetries),
				)
				metrics.SyncOperations.WithLabelValues("retry", "exhausted").Inc()
			}
		}
	}
}

// Stop 停止同步管理器
func (m *Manager) Stop() {
	close(m.syncQueue)
	m.wg.Wait()

	// 关闭所有 peer 连接
	for id, peer := range m.peers {
		if err := peer.Close(); err != nil {
			m.logger.Error("failed to close peer connection",
				zap.String("peer_id", id),
				zap.Error(err))
		}
	}

	m.logger.Info("sync manager stopped")
}

// Task 同步任务
type Task struct {
	FileID       string
	TargetCenter string
	Priority     int
	RetryCount   int // 当前重试次数
}

const (
	// MaxRetries 最大重试次数
	MaxRetries = 3
	// RetryBaseDelay 重试基础延迟
	RetryBaseDelay = 5 * time.Second
)

// PeerClient Peer 客户端
type PeerClient struct {
	endpoint   string
	conn       *grpc.ClientConn
	syncClient pb.NebulaSyncServiceClient
	fileClient pb.NebulaFileServiceClient
	logger     *zap.Logger
}

// NewPeerClient 创建 Peer 客户端
func NewPeerClient(endpoint string, logger *zap.Logger) *PeerClient {
	logger.Info("creating peer client", zap.String("endpoint", endpoint))

	// 配置 gRPC 连接选项
	opts := []grpc.DialOption{
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithKeepaliveParams(keepalive.ClientParameters{
			Time:                30 * time.Second,
			Timeout:             10 * time.Second,
			PermitWithoutStream: true,
		}),
		grpc.WithDefaultCallOptions(
			grpc.MaxCallRecvMsgSize(100*1024*1024), // 100MB
			grpc.MaxCallSendMsgSize(100*1024*1024), // 100MB
		),
	}

	// 建立连接
	conn, err := grpc.NewClient(endpoint, opts...)
	if err != nil {
		logger.Error("failed to create peer connection",
			zap.String("endpoint", endpoint),
			zap.Error(err))
		return &PeerClient{
			endpoint: endpoint,
			logger:   logger,
		}
	}

	logger.Info("peer client created", zap.String("endpoint", endpoint))

	return &PeerClient{
		endpoint:   endpoint,
		conn:       conn,
		syncClient: pb.NewNebulaSyncServiceClient(conn),
		fileClient: pb.NewNebulaFileServiceClient(conn),
		logger:     logger,
	}
}

// Close 关闭 Peer 连接
func (c *PeerClient) Close() error {
	if c.conn != nil {
		c.logger.Info("closing peer connection", zap.String("endpoint", c.endpoint))
		return c.conn.Close()
	}
	return nil
}

// GetFileVersion 获取远程文件版本
func (c *PeerClient) GetFileVersion(ctx context.Context, fileID string) (*pb.FileVersionResponse, error) {
	if c.syncClient == nil {
		return nil, fmt.Errorf("sync client not initialized")
	}

	return c.syncClient.GetFileVersion(ctx, &pb.FileVersionRequest{
		FileId: fileID,
	})
}

// IsConnected 检查连接状态
func (c *PeerClient) IsConnected() bool {
	return c.conn != nil && c.syncClient != nil
}

// SyncFile 同步文件到 peer
func (c *PeerClient) SyncFile(
	ctx context.Context,
	fileID string,
	sourceCenter string,
	metadata *database.FileMetadata,
	reader io.ReadCloser,
	compress bool,
) error {
	if c.syncClient == nil {
		return fmt.Errorf("sync client not initialized")
	}

	c.logger.Info("syncing file to peer",
		zap.String("file_id", fileID),
		zap.String("endpoint", c.endpoint),
		zap.Bool("compress", compress),
		zap.Int64("size", metadata.Size),
	)

	// 创建流
	stream, err := c.syncClient.SyncFile(ctx)
	if err != nil {
		return fmt.Errorf("failed to create sync stream: %w", err)
	}

	// 发送第一个消息（文件信息）
	pbMetadata := &pb.FileMetadata{
		Id:          metadata.ID,
		Path:        metadata.Path,
		Size:        metadata.Size,
		ContentType: metadata.ContentType,
		ChecksumMd5: metadata.ChecksumMD5,
		Version:     int32(metadata.Version),
		ProjectId:   metadata.ProjectID,
		CreatedAt:   metadata.CreatedAt.Unix(),
		ModifiedAt:  metadata.ModifiedAt.Unix(),
		IsUsdFile:   metadata.IsUSDFile,
	}

	if err := stream.Send(&pb.SyncFileRequest{
		Request: &pb.SyncFileRequest_Info{
			Info: &pb.SyncFileInfo{
				FileId:       fileID,
				SourceCenter: sourceCenter,
				Metadata:     pbMetadata,
				Compressed:   compress,
			},
		},
	}); err != nil {
		return fmt.Errorf("failed to send file info: %w", err)
	}

	// 准备数据流（可能带压缩）
	var dataReader io.Reader = reader
	if compress {
		// 创建 zstd 压缩器
		encoder, err := zstd.NewWriter(nil)
		if err != nil {
			return fmt.Errorf("failed to create compressor: %w", err)
		}
		defer func() {
			if err := encoder.Close(); err != nil {
				c.logger.Error("failed to close compressor", zap.Error(err))
			}
		}()

		// 使用管道进行压缩
		pr, pw := io.Pipe()
		go func() {
			defer func() {
				if err := pw.Close(); err != nil {
					c.logger.Error("failed to close compressor writer")
				}
			}()
			compressed := encoder.EncodeAll(nil, nil)
			buf := make([]byte, 1024*1024) // 1MB buffer
			for {
				n, err := reader.Read(buf)
				if n > 0 {
					compressed = encoder.EncodeAll(compressed[:0], buf[:n])
					if _, writeErr := pw.Write(compressed); writeErr != nil {
						if err := pw.CloseWithError(writeErr); err != nil {
							c.logger.Error("failed to close compressor writer", zap.Error(err))
						}
						return
					}
				}
				if err == io.EOF {
					break
				}
				if err != nil {
					if err := pw.CloseWithError(err); err != nil {
						c.logger.Error("failed to close compressor writer", zap.Error(err))
					}
					return
				}
			}
		}()
		dataReader = pr
	}

	// 流式发送数据块
	buf := make([]byte, 1024*1024) // 1MB chunks
	var totalSent int64
	for {
		n, err := dataReader.Read(buf)
		if n > 0 {
			if err := stream.Send(&pb.SyncFileRequest{
				Request: &pb.SyncFileRequest_Chunk{
					Chunk: buf[:n],
				},
			}); err != nil {
				return fmt.Errorf("failed to send chunk: %w", err)
			}
			totalSent += int64(n)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("failed to read data: %w", err)
		}
	}

	// 关闭发送并接收响应
	resp, err := stream.CloseAndRecv()
	if err != nil {
		return fmt.Errorf("failed to receive response: %w", err)
	}

	if !resp.Success {
		return fmt.Errorf("sync failed on peer: %s", resp.Error)
	}

	c.logger.Info("file synced to peer successfully",
		zap.String("file_id", fileID),
		zap.Int64("bytes_sent", totalSent),
		zap.String("checksum", resp.Checksum),
	)

	return nil
}
