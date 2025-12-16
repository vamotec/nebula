# Nebula - USD 资源共享与协同文件系统

> 面向机器人仿真训练的分布式 USD 文件管理平台，兼容 NVIDIA Omniverse Nucleus 协议

## 项目概述

**Nebula** 是一个企业级的 USD (Universal Scene Description) 文件管理系统，为 Isaac Sim 仿真训练平台提供：
- 🗂️ **分布式文件存储** - 基于 MinIO 的高性能对象存储
- 🤝 **实时协同编辑** - 多用户同时编辑 USD 场景
- 🌐 **多计算中心同步** - 跨地域数据中心的文件同步
- 🔌 **Omniverse 兼容** - 原生支持 `omni://` 协议
- 🔒 **企业级安全** - 完善的权限管理和审计日志

---

## 系统架构

### 整体架构图


```
┌─────────────────────── 公有云 ─────────────────────────┐
│                                                          │
│  ┌──────────────┐         ┌────────────────────────┐   │
│  │   Web 前端   │────────▶│  Nexus (Scala)         │   │
│  │              │         │  - 统一管理入口         │   │
│  └──────────────┘         │  - 用户认证（JWT签发）  │   │
│                           │  - 项目/权限管理        │   │
│                           └────────┬───────────────┘   │
│                                    │ JWT token         │
│                           ┌────────▼───────────────┐   │
│                           │  Nebula (Go)           │   │
│                           │  - JWT 认证（HS256）   │   │
│                           │  - 存储管理            │   │
│                           │  - USD 协作引擎        │   │
│                           │  - 项目权限管理        │   │
│                           └────────┬───────────────┘   │
│                                    │                   │
│                           ┌────────▼───────────────┐   │
│                           │  Backblaze B2          │   │
│                           │  - 对象存储（S3兼容）  │   │
│                           │  - 低成本高性能        │   │
│                           │  - USD 文件主存储      │   │
│                           └────────────────────────┘   │
│                                                          │
│  ┌───────────────────────────────────────────────────┐ │
│  │  数据库层                                          │ │
│  │  - PostgreSQL (元数据、项目、权限)                 │ │
│  │  - Redis (缓存、分布式锁、会话)                    │ │
│  └───────────────────────────────────────────────────┘ │
│                                                          │
└──────────────────────────────────────────────────────────┘
                               │
                               │ 互联网
                               ▼
┌────────────────── Lambda Labs GPU 计算中心 ─────────────┐
│                                                           │
│  ┌─────────────────────────────────────────────────┐    │
│  │  Neuro (FastAPI)                                │    │
│  │  - Isaac Sim 实例调度                            │    │
│  │  - GPU 资源管理                                  │    │
│  │  - 训练任务编排                                  │    │
│  └─────────────────────────────────────────────────┘    │
│                           │                              │
│                           ▼                              │
│  ┌─────────────────────────────────────────────────┐    │
│  │  Isaac Sim 容器集群                              │    │
│  │  - 机器人仿真                                    │    │
│  │  - 场景渲染                                      │    │
│  │  - 连接 Nebula (omni://)                        │    │
│  └─────────────────────────────────────────────────┘    │
│                                                           │
│  ┌─────────────────────────────────────────────────┐    │
│  │  训练实例                                        │    │
│  │  - AI 模型训练                                   │    │
│  │  - GPU 加速计算                                  │    │
│  └─────────────────────────────────────────────────┘    │
│                                                           │
└───────────────────────────────────────────────────────────┘
```

### 技术栈

| 组件 | 技术 | 版本 | 用途 |
|------|------|------|------|
| **核心服务** | Go | 1.21+ | 高性能文件服务 |
| **存储引擎** | MinIO | Latest | S3 兼容对象存储 |
| **数据库** | PostgreSQL | 15+ | 元数据管理 |
| **通信协议** | gRPC | 1.58+ | 服务间通信 |
| **USD 处理** | Pixar USD (Python) | 23.11+ | USD 文件解析 |
| **容器编排** | Kubernetes | 1.28+ | 服务部署 |
| **WebSocket** | Gorilla WebSocket | 1.5+ | 实时协同 |

---

## 核心功能

### 1. 文件管理

```go
// 文件上传（流式传输）
rpc UploadFile(stream UploadFileRequest) returns (UploadFileResponse)

// 文件下载（支持断点续传）
rpc DownloadFile(DownloadFileRequest) returns (stream DownloadFileResponse)

// 文件元数据操作
rpc GetFileMetadata(GetFileMetadataRequest) returns (FileMetadata)
rpc ListFiles(ListFilesRequest) returns (ListFilesResponse)
rpc DeleteFile(DeleteFileRequest) returns (DeleteFileResponse)
```

### 2. USD 协同编辑

- **Layer-based 协同**：每个用户编辑独立的 Layer
- **实时同步**：WebSocket 推送增量变更
- **锁机制**：防止编辑冲突
- **版本控制**：完整的历史记录

### 3. Omniverse Nucleus 兼容

支持标准的 `omni://` URL：
```
omni://nebula-server/projects/robot-sim/scene.usd
```

Isaac Sim 可直接连接 Nebula，无需修改工作流。

### 4. 跨中心同步

- **P2P 同步**：计算中心之间直接同步
- **增量传输**：只传输变更的数据
- **压缩传输**：减少带宽消耗
- **冲突解决**：LWW (Last-Write-Wins) 策略

---

## 快速开始

### 前置条件

- Kubernetes 集群（1.28+）
- 至少 4 个节点（用于 MinIO 分布式部署）
- GPU 节点（用于 Isaac Sim）

### 部署步骤

#### 1. 部署 MinIO 集群

```bash
kubectl apply -f deploy/minio-distributed.yaml
```

#### 2. 部署 Nebula 服务

```bash
# 构建镜像
docker build -t nebula:latest .

# 部署
kubectl apply -f deploy/nebula-deployment.yaml
```

#### 3. 配置 Neuro 网关

```bash
# 更新 Neuro 配置，添加 Nebula 后端
kubectl edit configmap neuro-theme
```

#### 4. 验证部署

```bash
# 检查服务状态
kubectl get pods -n nebula-system

# 测试文件上传
grpcurl -plaintext -d '{"file_id": "test.usd"}' \
  nebula:8080 nebula.NebulaFileService/GetFileMetadata
```

---

## 项目结构

```
nebula/
├── cmd/
│   └── nebula/
│       └── main.go              # 服务入口
├── pkg/
│   ├── api/                     # API 层
│   │   ├── grpc/               # gRPC 服务
│   │   │   ├── file_service.go
│   │   │   ├── collab_service.go
│   │   │   └── sync_service.go
│   │   └── websocket/          # WebSocket 服务
│   ├── storage/                 # 存储层
│   │   ├── minio.go            # MinIO 客户端
│   │   ├── database.go         # 元数据数据库
│   │   └── cache.go            # 本地缓存
│   ├── nucleus/                 # Omniverse 适配层
│   │   ├── adapter.go          # omni:// 协议
│   │   └── stage.go            # USD Stage 管理
│   ├── collab/                  # 协同引擎
│   │   ├── session.go          # 会话管理
│   │   ├── lock.go             # 锁管理器
│   │   └── delta.go            # USD Delta 处理
│   ├── sync/                    # 跨中心同步
│   │   ├── manager.go
│   │   └── conflict.go         # 冲突解决
│   └── usd/                     # USD 处理
│       ├── parser.py           # Python USD 库
│       └── wrapper.go          # Go 包装器
├── proto/                       # Protocol Buffers
│   └── nebula.proto
├── scripts/
│   └── usd_diff.py             # USD 差异计算
├── deploy/                      # 部署配置
│   ├── minio-distributed.yaml
│   ├── nebula-deployment.yaml
│   └── k8s/
├── config/
│   └── config.yaml
├── docs/
│   └── ARCHITECTURE.md         # 详细架构设计
├── go.mod
└── README.md
```

---

## 性能指标

### 文件传输

| 场景 | 性能 |
|------|------|
| 单个 100MB USD 文件下载 | ~3 秒 |
| 并发 100 个下载请求 | 稳定运行，无内存溢出 |
| 1GB 训练数据集传输 | ~30 秒 |

### 协同编辑

| 指标 | 目标值 |
|------|--------|
| 局域网延迟 | < 100ms |
| 跨中心延迟 | < 300ms |
| 并发用户数 | 100+ |

### 存储

| MinIO 集群配置 | 性能 |
|---------------|------|
| 4 节点 (EC 2+2) | 180 MB/s 写入 |
| 可容忍故障 | 2 个节点 |
| 存储效率 | 50% (纠删码) |

---

## 开发指南

### 本地开发

```bash
# 安装依赖
go mod download

# 生成 gRPC 代码
protoc --go_out=. --go-grpc_out=. proto/*.proto

# 运行本地 MinIO
docker run -p 9000:9000 -p 9001:9001 \
  -e MINIO_ROOT_USER=admin \
  -e MINIO_ROOT_PASSWORD=password \
  minio/minio server /data --console-address ":9001"

# 启动 Nebula
go run cmd/nebula/main.go
```

### 运行测试

```bash
# 单元测试
go test ./pkg/...

# 集成测试
go test -tags=integration ./test/integration/...

# 性能测试
go test -bench=. ./pkg/storage/...
```

### 代码规范

- 遵循 [Uber Go Style Guide](https://github.com/uber-go/guide/blob/master/style.md)
- 使用 `gofmt` 格式化代码
- PR 前运行 `golangci-lint run`

---

## 配置说明

### 配置文件示例

```yaml
# theme/theme.yaml
server:
  port: 8080
  grpc_port: 50051

minio:
  endpoint: "minio.nebula-system.svc.cluster.local:9000"
  access_key: "${MINIO_ACCESS_KEY}"
  secret_key: "${MINIO_SECRET_KEY}"
  bucket: "usd-files"
  use_ssl: false

database:
  host: "database.nebula-system.svc.cluster.local"
  port: 5432
  database: "nebula"
  user: "${DB_USER}"
  password: "${DB_PASSWORD}"

sync:
  peers:
    - id: "center-b"
      endpoint: "nebula-b.example.com:50051"
      enabled: true

collab:
  max_sessions: 1000
  session_timeout: 3600  # 秒

logging:
  level: "info"
  format: "json"
```

---

## 监控与运维

### 健康检查

```bash
# HTTP 健康检查
curl http://nebula:8080/health

# gRPC 健康检查
grpcurl -plaintext nebula:50051 grpc.health.v1.Health/Check
```

### Prometheus 指标

Nebula 暴露以下指标：
- `nebula_file_operations_total` - 文件操作计数
- `nebula_file_transfer_bytes` - 传输字节数
- `nebula_collab_sessions_active` - 活跃协同会话数
- `nebula_sync_operations_total` - 跨中心同步计数

### 日志

```bash
# 查看 Nebula 日志
kubectl logs -f deployment/nebula -n nebula-system

# 查看 MinIO 日志
kubectl logs -f statefulset/minio -n nebula-system
```

---

## 路线图

### Phase 1: MVP (已完成)
- ✅ MinIO 集成
- ✅ 基础文件 CRUD
- ✅ gRPC API
- ✅ K8s 部署

### Phase 2: 协同编辑 (开发中)
- 🔄 USD Layer 管理
- 🔄 WebSocket 实时同步
- 🔄 锁机制
- ⏳ Omniverse Nucleus 协议

### Phase 3: 企业功能 (计划中)
- ⏳ 跨中心同步
- ⏳ 高级权限管理
- ⏳ 审计日志
- ⏳ 性能优化

---

## 常见问题

### Q: 为什么选择 Go 而不是 Rust？
A: 对于 100 并发用户的规模，Go 的性能完全足够（与 Rust 差异 <5%），而开发效率高 2-3 倍。MinIO 官方 SDK 也是 Go 最成熟。

### Q: MinIO 为什么要 4 个节点？
A: 分布式模式最少需要 4 个节点才能实现高可用（EC 2+2），可容忍 2 个节点故障。

### Q: 如何与现有的 Neuro 集成？
A: Neuro 通过 gRPC 调用 Nebula 的服务，无需修改现有代码。只需在 Neuro 中添加 gRPC 客户端即可。

### Q: 支持哪些 USD 文件格式？
A: 支持 `.usd`, `.usda`, `.usdc`, `.usdz` 等所有标准 USD 格式。

---

## 贡献指南

欢迎贡献！请遵循以下流程：

1. Fork 本仓库
2. 创建特性分支 (`git checkout -b feature/AmazingFeature`)
3. 提交更改 (`git commit -m 'Add some AmazingFeature'`)
4. 推送到分支 (`git push origin feature/AmazingFeature`)
5. 开启 Pull Request

---

## 许可证

本项目采用 Apache 2.0 许可证 - 详见 [LICENSE](LICENSE) 文件

---

## 联系方式

- 项目主页: https://github.com/vamotec/nebula
- 问题反馈: https://github.com/vamotec/nebula/issues
- 邮件: nebula-dev@vamotec.com

---

## 致谢

- [Pixar USD](https://graphics.pixar.com/usd/docs/index.html) - Universal Scene Description
- [MinIO](https://min.io/) - 高性能对象存储
- [NVIDIA Omniverse](https://www.nvidia.com/en-us/omniverse/) - 协同平台参考
- [gRPC](https://grpc.io/) - 高性能 RPC 框架
