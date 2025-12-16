package grpc

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/vamotec/nebula/pkg/metrics"
	"github.com/vamotec/nebula/pkg/storage"
	"github.com/vamotec/nebula/pkg/storage/database"
	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/vamotec/nebula/pkg/api/grpc/pb/proto"
)

type FileServiceServer struct {
	pb.UnimplementedNebulaFileServiceServer
	storage  *storage.MinIOStorage
	database *database.Database
	logger   *zap.Logger
}

func RegisterFileService(
	server *grpc.Server,
	minioStorage *storage.MinIOStorage,
	database *database.Database,
	logger *zap.Logger,
) {
	pb.RegisterNebulaFileServiceServer(server, &FileServiceServer{
		storage:  minioStorage,
		database: database,
		logger:   logger,
	})
}

// UploadFile 实现文件上传
func (s *FileServiceServer) UploadFile(stream pb.NebulaFileService_UploadFileServer) error {
	startTime := time.Now()
	defer func() {
		duration := time.Since(startTime).Seconds()
		metrics.GRPCRequestDuration.WithLabelValues("NebulaFileService", "UploadFile").Observe(duration)
	}()

	// 接收第一个消息（元数据）
	req, err := stream.Recv()
	if err != nil {
		metrics.GRPCRequestsTotal.WithLabelValues("NebulaFileService", "UploadFile", "error").Inc()
		return status.Errorf(codes.Internal, "failed to receive metadata: %v", err)
	}

	fileInfo := req.GetInfo()
	if fileInfo == nil {
		return status.Error(codes.InvalidArgument, "first message must contain file info")
	}

	s.logger.Info("receiving file",
		zap.String("file_id", fileInfo.FileId),
		zap.String("path", fileInfo.Path),
		zap.Int64("size", fileInfo.Size),
	)

	// 创建管道用于流式上传
	pipeReader, pipeWriter := io.Pipe()
	defer func() {
		if err := pipeWriter.Close(); err != nil {
			s.logger.Error("failed to close pipe writer", zap.Error(err))
		}
	}()

	// 在 goroutine 中上传到 MinIO
	uploadDone := make(chan error, 1)
	var uploadResult *storage.UploadResult

	go func() {
		defer func() {
			if err := pipeWriter.Close(); err != nil {
				s.logger.Error("failed to close pipe writer", zap.Error(err))
			}
		}()
		result, err := s.storage.UploadFile(
			context.Background(),
			fileInfo.FileId,
			pipeReader,
			fileInfo.Size,
			fileInfo.ContentType,
		)
		uploadResult = result
		uploadDone <- err
	}()

	// 接收数据块并写入管道
	var totalBytes int64
	for {
		req, err := stream.Recv()
		if err == io.EOF {
			// 客户端完成发送
			if err := pipeWriter.Close(); err != nil {
				// 注意：io.Pipe 的 Close 理论上不会返回 error，但为了 lint 合规可加
				s.logger.Warn("unexpected error on pipe close", zap.Error(err))
			}
			break
		}
		if err != nil {
			if err := pipeWriter.CloseWithError(err); err != nil {
				s.logger.Warn("unexpected error on pipe close", zap.Error(err))
			}
			return status.Errorf(codes.Internal, "failed to receive chunk: %v", err)
		}

		chunk := req.GetChunk()
		n, err := pipeWriter.Write(chunk)
		if err != nil {
			return status.Errorf(codes.Internal, "failed to write chunk: %v", err)
		}
		totalBytes += int64(n)
	}

	// 等待上传完成
	if err := <-uploadDone; err != nil {
		return status.Errorf(codes.Internal, "failed to upload file: %v", err)
	}

	// 保存元数据到数据库
	metadata := &database.FileMetadata{
		ID:          fileInfo.FileId,
		Path:        fileInfo.Path,
		Size:        totalBytes,
		ContentType: fileInfo.ContentType,
		ChecksumMD5: uploadResult.ETag,
		Version:     1,
		ProjectID:   fileInfo.ProjectId,
	}

	if err := s.database.SaveFileMetadata(context.Background(), metadata); err != nil {
		s.logger.Error("failed to save metadata", zap.Error(err))
		// 继续，不阻塞响应
	}

	s.logger.Info("file uploaded successfully",
		zap.String("file_id", fileInfo.FileId),
		zap.Int64("size", totalBytes),
		zap.String("checksum", uploadResult.ETag),
	)

	// 记录指标
	metrics.GRPCRequestsTotal.WithLabelValues("NebulaFileService", "UploadFile", "success").Inc()
	metrics.FileUploadSize.Observe(float64(totalBytes))

	// 返回响应
	return stream.SendAndClose(&pb.UploadFileResponse{
		FileId:        fileInfo.FileId,
		UploadedBytes: totalBytes,
		Checksum:      uploadResult.ETag,
		VersionId:     uploadResult.VersionID,
	})
}

// DownloadFile 实现文件下载
func (s *FileServiceServer) DownloadFile(req *pb.DownloadFileRequest, stream pb.NebulaFileService_DownloadFileServer) error {
	startTime := time.Now()
	defer func() {
		duration := time.Since(startTime).Seconds()
		metrics.GRPCRequestDuration.WithLabelValues("NebulaFileService", "DownloadFile").Observe(duration)
	}()

	s.logger.Info("downloading file",
		zap.String("file_id", req.FileId),
		zap.String("version_id", req.VersionId),
	)

	// 从 MinIO 获取对象
	object, err := s.storage.DownloadFile(context.Background(), req.FileId, req.VersionId)
	if err != nil {
		metrics.GRPCRequestsTotal.WithLabelValues("NebulaFileService", "DownloadFile", "error").Inc()
		return status.Errorf(codes.NotFound, "file not found: %v", err)
	}
	defer func() {
		if err := object.Close(); err != nil {
			s.logger.Error("failed to close object", zap.Error(err))
		}
	}()

	// 流式发送
	buf := make([]byte, 1024*1024) // 1MB buffer
	var totalSent int64

	for {
		n, err := object.Read(buf)
		if err == io.EOF {
			break
		}
		if err != nil {
			return status.Errorf(codes.Internal, "failed to read file: %v", err)
		}

		if err := stream.Send(&pb.DownloadFileResponse{
			Chunk: buf[:n],
		}); err != nil {
			return status.Errorf(codes.Internal, "failed to send chunk: %v", err)
		}

		totalSent += int64(n)
	}

	s.logger.Info("file downloaded successfully",
		zap.String("file_id", req.FileId),
		zap.Int64("bytes_sent", totalSent),
	)

	// 记录指标
	metrics.GRPCRequestsTotal.WithLabelValues("NebulaFileService", "DownloadFile", "success").Inc()
	metrics.FileDownloadSize.Observe(float64(totalSent))

	return nil
}

// GetFileMetadata 获取文件元数据
func (s *FileServiceServer) GetFileMetadata(ctx context.Context, req *pb.GetFileMetadataRequest) (*pb.FileMetadata, error) {
	metadata, err := s.database.GetFileMetadata(req.FileId)
	if err != nil {
		return nil, status.Errorf(codes.NotFound, "file not found: %v", err)
	}

	return &pb.FileMetadata{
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
	}, nil
}

// ListFiles 列出文件
func (s *FileServiceServer) ListFiles(ctx context.Context, req *pb.ListFilesRequest) (*pb.ListFilesResponse, error) {
	files, err := s.database.ListFiles(req.ProjectId, int(req.Limit), int(req.Offset))
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list files: %v", err)
	}

	var pbFiles []*pb.FileMetadata
	for _, file := range files {
		pbFiles = append(pbFiles, &pb.FileMetadata{
			Id:          file.ID,
			Path:        file.Path,
			Size:        file.Size,
			ContentType: file.ContentType,
			ChecksumMd5: file.ChecksumMD5,
			Version:     int32(file.Version),
			ProjectId:   file.ProjectID,
			CreatedAt:   file.CreatedAt.Unix(),
			ModifiedAt:  file.ModifiedAt.Unix(),
			IsUsdFile:   file.IsUSDFile,
		})
	}

	return &pb.ListFilesResponse{
		Files: pbFiles,
		Total: int32(len(pbFiles)),
	}, nil
}

// DeleteFile 删除文件
func (s *FileServiceServer) DeleteFile(ctx context.Context, req *pb.DeleteFileRequest) (*pb.DeleteFileResponse, error) {
	s.logger.Info("deleting file",
		zap.String("file_id", req.FileId),
		zap.Bool("permanent", req.Permanent),
	)

	// 获取文件元数据
	meta, err := s.database.GetFileMetadata(req.FileId)
	if err != nil {
		s.logger.Error("failed to get file metadata", zap.Error(err))
		return &pb.DeleteFileResponse{
			Success: false,
			Message: "file not found",
		}, nil
	}

	if req.Permanent {
		// 硬删除：从 MinIO 和数据库中完全删除
		// 1. 从 MinIO 删除物理文件
		if err := s.storage.DeleteFile(ctx, meta.Path); err != nil {
			s.logger.Error("failed to delete file from MinIO",
				zap.String("path", meta.Path),
				zap.Error(err))
			return &pb.DeleteFileResponse{
				Success: false,
				Message: fmt.Sprintf("failed to delete file from storage: %v", err),
			}, nil
		}

		// 2. 从数据库硬删除记录
		if err := s.database.HardDeleteFile(req.FileId); err != nil {
			s.logger.Error("failed to hard delete metadata", zap.Error(err))
			return &pb.DeleteFileResponse{
				Success: false,
				Message: fmt.Sprintf("failed to delete file metadata: %v", err),
			}, nil
		}

		s.logger.Info("file permanently deleted", zap.String("file_id", req.FileId))
		return &pb.DeleteFileResponse{
			Success: true,
			Message: "file permanently deleted",
		}, nil
	} else {
		// 软删除：只在数据库中标记为已删除，保留 MinIO 中的文件
		if err := s.database.DeleteFile(req.FileId); err != nil {
			s.logger.Error("failed to soft delete metadata", zap.Error(err))
			return &pb.DeleteFileResponse{
				Success: false,
				Message: fmt.Sprintf("failed to delete file: %v", err),
			}, nil
		}

		s.logger.Info("file soft deleted", zap.String("file_id", req.FileId))
		return &pb.DeleteFileResponse{
			Success: true,
			Message: "file deleted (can be restored)",
		}, nil
	}
}

// ListVersions 列出文件版本
func (s *FileServiceServer) ListVersions(ctx context.Context, req *pb.ListVersionsRequest) (*pb.ListVersionsResponse, error) {
	s.logger.Info("listing file versions", zap.String("file_id", req.FileId))

	// 验证请求参数
	if req.FileId == "" {
		return nil, status.Error(codes.InvalidArgument, "file_id is required")
	}

	// 设置默认 limit
	limit := req.Limit
	if limit <= 0 || limit > 100 {
		limit = 50
	}

	// 获取文件元数据，验证文件是否存在
	meta, err := s.database.GetFileMetadata(req.FileId)
	if err != nil {
		s.logger.Error("failed to get file metadata", zap.Error(err))
		return nil, status.Error(codes.NotFound, "file not found")
	}

	// 从 MinIO 获取对象版本列表
	objectVersions, err := s.storage.ListObjectVersions(ctx, meta.Path)
	if err != nil {
		s.logger.Error("failed to list object versions from MinIO",
			zap.String("path", meta.Path),
			zap.Error(err))
		return nil, status.Error(codes.Internal, "failed to list versions")
	}

	// 转换为 protobuf 格式
	var pbVersions []*pb.FileVersion
	for i, v := range objectVersions {
		if i >= int(limit) {
			break
		}

		// 尝试从 LastModified 获取时间戳
		var createdAt int64
		if t, ok := v.LastModified.(interface{ Unix() int64 }); ok {
			createdAt = t.Unix()
		}

		pbVersions = append(pbVersions, &pb.FileVersion{
			VersionId: v.VersionID,
			CreatedAt: createdAt,
			Size:      v.Size,
			Checksum:  v.ETag,
			// Author 字段目前为空，未来可以从数据库的 file_versions 表中获取
		})
	}

	s.logger.Info("file versions listed",
		zap.String("file_id", req.FileId),
		zap.Int("count", len(pbVersions)),
	)

	return &pb.ListVersionsResponse{
		Versions: pbVersions,
	}, nil
}
