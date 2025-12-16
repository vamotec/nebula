# Nebula 快速开始指南

本指南将帮助你快速搭建 Nebula 开发环境并开始开发。

## 前置要求

### 必需
- **Go** 1.21+ ([安装指南](https://go.dev/doc/install))
- **Docker** 20.10+ ([安装指南](https://docs.docker.com/get-docker/))
- **Docker Compose** ([安装指南](https://docs.docker.com/compose/install/))

### 可选（用于生产部署）
- **Kubernetes** 1.28+ ([安装指南](https://kubernetes.io/docs/setup/))
- **kubectl** ([安装指南](https://kubernetes.io/docs/tasks/tools/))

### 开发工具（推荐）
- **protoc** (Protocol Buffers 编译器)
- **golangci-lint** (Go 代码检查工具)

---

## 快速开始（本地开发）

### 1. 克隆项目

```bash
cd /Users/mofan/Robot/mosia/nebula
```

### 2. 初始化开发环境

安装必要的 Go 工具：

```bash
make dev-init
```

这将安装：
- `protoc-gen-go` - Protobuf Go 代码生成器
- `protoc-gen-go-grpc` - gRPC Go 代码生成器
- `golangci-lint` - Go 代码检查工具

### 3. 生成 Protobuf 代码

```bash
make proto
```

**注意**：首次运行需要安装 `protoc` 编译器：

```bash
# macOS
brew install protobuf

# Ubuntu/Debian
sudo apt install -y protobuf-compiler

# 验证安装
protoc --version
```

### 4. 启动依赖服务

使用 Docker Compose 启动 MinIO、PostgreSQL 和 Redis：

```bash
make dev-up
```

这将启动：
- **MinIO** - `http://localhost:9000` (Console: `http://localhost:9001`)
  - 用户名: `admin`
  - 密码: `password123`
- **PostgreSQL** - `localhost:5432`
- **Redis** - `localhost:6379`

查看服务状态：

```bash
docker-compose -f deploy/docker/docker-compose.dev.yaml ps
```

### 5. 配置环境变量

创建本地配置文件（可选）：

```bash
cp theme/theme.yaml theme/theme.local.yaml
```

编辑 `config/local.yaml`，修改 MinIO 连接信息：

```yaml
minio:
  endpoint: "localhost:9000"
  access_key_id: "admin"
  secret_access_key: "password123"
```

或者设置环境变量：

```bash
export MINIO_ACCESS_KEY=admin
export MINIO_SECRET_KEY=password123
export DB_PASSWORD=nebula123
```

### 6. 运行 Nebula

```bash
make run
```

或直接使用 Go：

```bash
go run cmd/nebula/main.go
```

服务启动后：
- **HTTP 服务**: `http://localhost:8080`
- **gRPC 服务**: `localhost:50051`

### 7. 验证服务

健康检查：

```bash
curl http://localhost:8080/health
# 输出: OK

curl http://localhost:8080/ready
# 输出: Ready
```

测试 gRPC 服务（需要安装 `grpcurl`）：

```bash
# 安装 grpcurl
brew install grpcurl  # macOS
# 或
go install github.com/fullstorydev/grpcurl/cmd/grpcurl@latest

# 查看可用服务
grpcurl -plaintext localhost:50051 list

# 测试健康检查
grpcurl -plaintext localhost:50051 grpc.health.v1.Health/Check
```

---

## 开发工作流

### 编译代码

```bash
make build
```

编译后的二进制文件在 `bin/nebula`。

### 运行测试

```bash
make test
```

生成覆盖率报告：

```bash
make test-coverage
```

### 代码格式化

```bash
make fmt
```

### 代码检查

```bash
make lint
```

### 修改 Protobuf 定义

1. 编辑 `proto/nebula.proto`
2. 重新生成代码：

```bash
make proto
```

3. 重启服务

---

## Docker 开发

### 构建 Docker 镜像

```bash
make docker-build
```

### 运行 Docker 容器

```bash
docker run -d \
  --name nebula \
  -p 8080:8080 \
  -p 50051:50051 \
  -e MINIO_ACCESS_KEY=admin \
  -e MINIO_SECRET_KEY=password123 \
  -e DB_PASSWORD=nebula123 \
  nebula:latest
```

### 查看日志

```bash
docker logs -f nebula
```

---

## Kubernetes 部署

### 前置条件

- 运行的 Kubernetes 集群
- `kubectl` 已配置

### 部署到 K8s

```bash
make k8s-deploy
```

这将部署：
1. Namespace (`nebula-system`)
2. MinIO 集群 (4 节点)
3. PostgreSQL
4. Redis
5. Nebula 服务

### 查看状态

```bash
make k8s-status
```

或：

```bash
kubectl get all -n nebula-system
```

### 查看日志

```bash
make k8s-logs
```

### 访问服务

使用 Port Forward：

```bash
# Nebula HTTP
kubectl port-forward -n nebula-system svc/nebula 8080:8080

# Nebula gRPC
kubectl port-forward -n nebula-system svc/nebula 50051:50051

# MinIO Console
kubectl port-forward -n nebula-system svc/minio 9001:9001
```

### 删除部署

```bash
make k8s-delete
```

---

## 常见问题

### Q: 编译时找不到 protoc-gen-go

**A**: 运行 `make dev-init` 安装所需工具，确保 `$GOPATH/bin` 在 PATH 中：

```bash
export PATH=$PATH:$(go env GOPATH)/bin
```

### Q: 无法连接 MinIO

**A**: 检查 MinIO 是否启动：

```bash
docker-compose -f deploy/docker/docker-compose.dev.yaml ps
```

查看 MinIO 日志：

```bash
docker logs nebula-minio
```

### Q: 数据库连接失败

**A**: 确保 PostgreSQL 已就绪：

```bash
docker exec nebula-database pg_isready -U nebula
```

### Q: Python USD 库安装失败

**A**: 在 Dockerfile 构建阶段可能会遇到，尝试：

```bash
# 使用清华镜像源
pip install -i https://pypi.tuna.tsinghua.edu.cn/simple usd-core
```

---

## 下一步

- 📖 阅读 [ARCHITECTURE.md](ARCHITECTURE.md) 了解架构设计
- 🔧 查看 [proto/nebula.proto](../proto/nebula.proto) 了解 API 定义
- 🚀 开始开发你的第一个功能！

---

## 获取帮助

- **文档**: 查看 `docs/` 目录
- **问题反馈**: 提交 Issue
- **贡献代码**: 查看 CONTRIBUTING.md (待创建)

Happy Coding! 🎉
