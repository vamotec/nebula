package storage

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/vamotec/nebula/pkg/config"
	"go.uber.org/zap"
)

type MinIOStorage struct {
	client *minio.Client
	bucket string
	logger *zap.Logger
}

func NewMinIOStorage(cfg config.MinIOConfig, logger *zap.Logger) (*MinIOStorage, error) {
	logger.Info("initializing MinIO storage",
		zap.String("endpoint", cfg.Endpoint),
		zap.String("bucket", cfg.Bucket),
		zap.Bool("use_ssl", cfg.UseSSL),
		zap.String("region", cfg.Region))

	client, err := minio.New(cfg.Endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.AccessKeyID, cfg.SecretAccessKey, ""),
		Secure: cfg.UseSSL,
		//Region: cfg.Region,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create MinIO client: %w", err)
	}

	storage := &MinIOStorage{
		client: client,
		bucket: cfg.Bucket,
		logger: logger,
	}

	// 确保 bucket 存在
	if err := storage.ensureBucket(context.Background()); err != nil {
		return nil, fmt.Errorf("failed to ensure bucket: %w", err)
	}

	// 启用版本控制
	if err := storage.enableVersioning(context.Background()); err != nil {
		logger.Warn("failed to enable versioning", zap.Error(err))
	}

	logger.Info("MinIO storage initialized",
		zap.String("endpoint", cfg.Endpoint),
		zap.String("bucket", cfg.Bucket),
	)

	return storage, nil
}

func (s *MinIOStorage) ensureBucket(ctx context.Context) error {
	s.logger.Info("checking if bucket exists", zap.String("bucket", s.bucket))

	// 添加超时
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	// 先测试连接
	s.logger.Info("testing MinIO connectivity", zap.String("endpoint", s.client.EndpointURL().String()))

	exists, err := s.client.BucketExists(ctx, s.bucket)
	if err != nil {
		s.logger.Error("failed to check bucket existence",
			zap.String("bucket", s.bucket),
			zap.String("endpoint", s.client.EndpointURL().String()),
			zap.Error(err))
		return err
	}

	s.logger.Info("bucket existence check result",
		zap.String("bucket", s.bucket),
		zap.Bool("exists", exists))

	if !exists {
		s.logger.Info("creating bucket", zap.String("bucket", s.bucket))
		err = s.client.MakeBucket(ctx, s.bucket, minio.MakeBucketOptions{})
		if err != nil {
			s.logger.Error("failed to create bucket",
				zap.String("bucket", s.bucket),
				zap.Error(err))
			return err
		}
		s.logger.Info("created bucket", zap.String("bucket", s.bucket))
	}

	return nil
}

func (s *MinIOStorage) enableVersioning(ctx context.Context) error {
	return s.client.EnableVersioning(ctx, s.bucket)
}

// UploadFile 上传文件
func (s *MinIOStorage) UploadFile(ctx context.Context, objectName string, reader io.Reader, size int64, contentType string) (*UploadResult, error) {
	info, err := s.client.PutObject(ctx, s.bucket, objectName, reader, size,
		minio.PutObjectOptions{
			ContentType: contentType,
		})
	if err != nil {
		return nil, fmt.Errorf("failed to upload file: %w", err)
	}

	s.logger.Info("file uploaded",
		zap.String("object", objectName),
		zap.Int64("size", info.Size),
		zap.String("version", info.VersionID),
	)

	return &UploadResult{
		ObjectName: objectName,
		Size:       info.Size,
		VersionID:  info.VersionID,
		ETag:       info.ETag,
	}, nil
}

// DownloadFile 下载文件
func (s *MinIOStorage) DownloadFile(ctx context.Context, objectName string, versionID string) (io.ReadCloser, error) {
	opts := minio.GetObjectOptions{}
	if versionID != "" {
		opts.VersionID = versionID
	}

	object, err := s.client.GetObject(ctx, s.bucket, objectName, opts)
	if err != nil {
		return nil, fmt.Errorf("failed to get object: %w", err)
	}

	return object, nil
}

// GetObjectInfo 获取对象信息
func (s *MinIOStorage) GetObjectInfo(ctx context.Context, objectName string) (*ObjectInfo, error) {
	stat, err := s.client.StatObject(ctx, s.bucket, objectName, minio.StatObjectOptions{})
	if err != nil {
		return nil, fmt.Errorf("failed to stat object: %w", err)
	}

	return &ObjectInfo{
		Key:          stat.Key,
		Size:         stat.Size,
		ETag:         stat.ETag,
		ContentType:  stat.ContentType,
		LastModified: stat.LastModified,
		VersionID:    stat.VersionID,
		Metadata:     stat.UserMetadata,
	}, nil
}

// CopyFile 复制文件
func (s *MinIOStorage) CopyFile(ctx context.Context, srcObjectName, dstObjectName string) (*ObjectInfo, error) {
	// 设置源对象
	src := minio.CopySrcOptions{
		Bucket: s.bucket,
		Object: srcObjectName,
	}

	// 设置目标对象
	dst := minio.CopyDestOptions{
		Bucket: s.bucket,
		Object: dstObjectName,
	}

	// 执行复制
	uploadInfo, err := s.client.CopyObject(ctx, dst, src)
	if err != nil {
		return nil, fmt.Errorf("failed to copy object: %w", err)
	}

	s.logger.Info("file copied",
		zap.String("from", srcObjectName),
		zap.String("to", dstObjectName),
		zap.Int64("size", uploadInfo.Size),
	)

	// 获取目标文件信息
	stat, err := s.client.StatObject(ctx, s.bucket, dstObjectName, minio.StatObjectOptions{})
	if err != nil {
		return nil, fmt.Errorf("failed to stat copied object: %w", err)
	}

	return &ObjectInfo{
		Key:          stat.Key,
		Size:         stat.Size,
		ETag:         stat.ETag,
		ContentType:  stat.ContentType,
		LastModified: stat.LastModified,
		VersionID:    stat.VersionID,
		Metadata:     stat.UserMetadata,
	}, nil
}

// DeleteFile 删除文件
func (s *MinIOStorage) DeleteFile(ctx context.Context, objectName string) error {
	err := s.client.RemoveObject(ctx, s.bucket, objectName, minio.RemoveObjectOptions{})
	if err != nil {
		return fmt.Errorf("failed to delete object: %w", err)
	}

	s.logger.Info("file deleted", zap.String("object", objectName))
	return nil
}

// ListObjects 列出对象
func (s *MinIOStorage) ListObjects(ctx context.Context, prefix string, recursive bool) ([]ObjectInfo, error) {
	objectCh := s.client.ListObjects(ctx, s.bucket, minio.ListObjectsOptions{
		Prefix:    prefix,
		Recursive: recursive,
	})

	var objects []ObjectInfo
	for object := range objectCh {
		if object.Err != nil {
			return nil, object.Err
		}

		objects = append(objects, ObjectInfo{
			Key:          object.Key,
			Size:         object.Size,
			ETag:         object.ETag,
			LastModified: object.LastModified,
		})
	}

	return objects, nil
}

// ListObjectVersions 列出对象的所有版本
func (s *MinIOStorage) ListObjectVersions(ctx context.Context, objectName string) ([]ObjectVersion, error) {
	// 使用 ListObjects 的 WithVersions 选项
	objectCh := s.client.ListObjects(ctx, s.bucket, minio.ListObjectsOptions{
		Prefix:       objectName,
		WithVersions: true,
	})

	var versions []ObjectVersion
	for object := range objectCh {
		if object.Err != nil {
			return nil, fmt.Errorf("failed to list versions: %w", object.Err)
		}

		// 只返回完全匹配的对象名称
		if object.Key != objectName {
			continue
		}

		versions = append(versions, ObjectVersion{
			VersionID:    object.VersionID,
			Key:          object.Key,
			Size:         object.Size,
			ETag:         object.ETag,
			LastModified: object.LastModified,
			IsLatest:     object.IsLatest,
		})
	}

	s.logger.Info("listed object versions",
		zap.String("object", objectName),
		zap.Int("count", len(versions)),
	)

	return versions, nil
}

// Ping 检查连接
func (s *MinIOStorage) Ping() error {
	ctx := context.Background()
	_, err := s.client.BucketExists(ctx, s.bucket)
	return err
}

// UploadResult 上传结果
type UploadResult struct {
	ObjectName string
	Size       int64
	VersionID  string
	ETag       string
}

// ObjectInfo 对象信息
type ObjectInfo struct {
	Key          string
	Size         int64
	ETag         string
	ContentType  string
	LastModified interface{}
	VersionID    string
	Metadata     map[string]string
}

// ObjectVersion 对象版本信息
type ObjectVersion struct {
	VersionID    string
	Key          string
	Size         int64
	ETag         string
	LastModified interface{}
	IsLatest     bool
}
