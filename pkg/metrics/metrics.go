package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	// GRPCRequestsTotal gRPC 请求总数
	GRPCRequestsTotal = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "nebula_grpc_requests_total",
			Help: "Total number of gRPC requests",
		},
		[]string{"service", "method", "status"},
	)

	// GRPCRequestDuration gRPC 请求延迟
	GRPCRequestDuration = promauto.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "nebula_grpc_request_duration_seconds",
			Help:    "Duration of gRPC requests in seconds",
			Buckets: prometheus.DefBuckets,
		},
		[]string{"service", "method"},
	)

	// FileUploadSize 文件上传大小
	FileUploadSize = promauto.NewHistogram(
		prometheus.HistogramOpts{
			Name:    "nebula_file_upload_bytes",
			Help:    "Size of uploaded files in bytes",
			Buckets: prometheus.ExponentialBuckets(1024, 2, 20), // 1KB to 512MB
		},
	)

	// FileDownloadSize 文件下载大小
	FileDownloadSize = promauto.NewHistogram(
		prometheus.HistogramOpts{
			Name:    "nebula_file_download_bytes",
			Help:    "Size of downloaded files in bytes",
			Buckets: prometheus.ExponentialBuckets(1024, 2, 20), // 1KB to 512MB
		},
	)

	// ActiveConnections 当前活跃连接数
	ActiveConnections = promauto.NewGauge(
		prometheus.GaugeOpts{
			Name: "nebula_active_connections",
			Help: "Number of active gRPC connections",
		},
	)

	// MinIOOperations MinIO 操作计数
	MinIOOperations = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "nebula_minio_operations_total",
			Help: "Total number of MinIO operations",
		},
		[]string{"operation", "status"},
	)

	// DatabaseOperations 数据库操作计数
	DatabaseOperations = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "nebula_database_operations_total",
			Help: "Total number of database operations",
		},
		[]string{"operation", "status"},
	)

	// CollabSessions 协作会话数
	CollabSessions = promauto.NewGauge(
		prometheus.GaugeOpts{
			Name: "nebula_collab_sessions",
			Help: "Number of active collaboration sessions",
		},
	)

	// SyncOperations 同步操作计数
	SyncOperations = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "nebula_sync_operations_total",
			Help: "Total number of cross-datacenter sync operations",
		},
		[]string{"operation", "status"},
	)

	// CollabDeltaOperations Delta 操作计数
	CollabDeltaOperations = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "nebula_collab_delta_operations_total",
			Help: "Total number of USD Delta operations",
		},
		[]string{"operation", "status"},
	)

	// CollabLockOperations 锁操作计数
	CollabLockOperations = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "nebula_collab_lock_operations_total",
			Help: "Total number of collaboration lock operations",
		},
		[]string{"operation", "status"},
	)

	// CollabActivePrims 当前被锁定的 Prim 数量
	CollabActivePrims = promauto.NewGauge(
		prometheus.GaugeOpts{
			Name: "nebula_collab_active_prims",
			Help: "Number of currently locked USD Prims",
		},
	)
)
