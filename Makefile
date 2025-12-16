.PHONY: help proto build test clean docker-build docker-push k8s-deploy k8s-delete run

# 变量
PROJECT_NAME := nebula
DOCKER_REGISTRY := vamotec.com
DOCKER_IMAGE := $(DOCKER_REGISTRY)/$(PROJECT_NAME)
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
PROTO_DIR := proto
PKG_DIR := pkg/api/grpc/pb

# 默认目标
help:
	@echo "Nebula Makefile Commands:"
	@echo ""
	@echo "Build & Run:"
	@echo "  make proto           - Generate protobuf code"
	@echo "  make build           - Build Go binary"
	@echo "  make run             - Run locally"
	@echo "  make test            - Run tests"
	@echo "  make clean           - Clean build artifacts"
	@echo ""
	@echo "Database Migrations:"
	@echo "db-diff                - Generate migration"
	@echo ""
	@echo "Development:"
	@echo "  make dev-up          - Start local services (Docker Compose)"
	@echo "  make dev-down        - Stop local services"
	@echo "  make dev-status      - Show local services status"
	@echo "  make dev-logs        - Show local services logs"
	@echo ""
	@echo "Docker:"
	@echo "  make docker-build    - Build Docker image"
	@echo "  make docker-push     - Push Docker image"
	@echo ""
	@echo "Kubernetes:"
	@echo "  make k8s-deploy      - Deploy to Kubernetes"
	@echo "  make k8s-delete      - Delete from Kubernetes"
	@echo "  make k8s-status      - Show Kubernetes status"

# 生成 protobuf 代码
proto:
	@echo "Generating protobuf code..."
	@mkdir -p $(PKG_DIR)
	protoc --go_out=$(PKG_DIR) --go_opt=paths=source_relative \
		--go-grpc_out=$(PKG_DIR) --go-grpc_opt=paths=source_relative \
		$(PROTO_DIR)/*.proto
	@echo "Protobuf code generated successfully"

# 构建 Go 二进制
build:
	@echo "Building $(PROJECT_NAME)..."
	CGO_ENABLED=0 go build -ldflags="-w -s -X main.Version=$(VERSION)" \
		-o bin/$(PROJECT_NAME) ./cmd/$(PROJECT_NAME)
	@echo "Build complete: bin/$(PROJECT_NAME)"

# 运行测试
test:
	@echo "Running tests..."
	go test -v -race -coverprofile=coverage.out ./...
	@echo "Tests complete"

# 运行测试覆盖率
test-coverage: test
	go tool cover -html=coverage.out -o coverage.html
	@echo "Coverage report generated: coverage.html"

# 清理构建产物
clean:
	@echo "Cleaning..."
	rm -rf bin/
	rm -f coverage.out coverage.html
	@echo "Clean complete"

# 格式化代码
fmt:
	@echo "Formatting code..."
	go fmt ./...
	@echo "Format complete"

# 代码检查
lint:
	@echo "Running linters..."
	golangci-lint run
	@echo "Lint complete"

# 构建 Docker 镜像
docker-build:
	@echo "Building Docker image $(DOCKER_IMAGE):$(VERSION)..."
	docker build --platform linux/amd64 -t $(DOCKER_IMAGE):$(VERSION) .
	docker tag $(DOCKER_IMAGE):$(VERSION) $(DOCKER_IMAGE):latest
	@echo "Docker image built: $(DOCKER_IMAGE):$(VERSION)"

# 推送 Docker 镜像
docker-push: docker-build
	@echo "Pushing Docker image..."
	docker push $(DOCKER_IMAGE):$(VERSION)
	docker push $(DOCKER_IMAGE):latest
	@echo "Docker image pushed"

# 本地运行（需要先启动依赖服务）
run:
	@echo "Running $(PROJECT_NAME) locally..."
	go run ./cmd/$(PROJECT_NAME)

# 部署到 Kubernetes
k8s-deploy:
	@echo "Deploying to Kubernetes..."
	kubectl apply -f deploy/k8s/namespace.yaml
	kubectl apply -f deploy/k8s/minio.yaml
	kubectl apply -f deploy/k8s/postgres.yaml
	kubectl apply -f deploy/k8s/redis.yaml
	kubectl apply -f deploy/k8s/nebula.yaml
	@echo "Deployment complete"

# 从 Kubernetes 删除
k8s-delete:
	@echo "Deleting from Kubernetes..."
	kubectl delete -f deploy/k8s/nebula.yaml
	kubectl delete -f deploy/k8s/redis.yaml
	kubectl delete -f deploy/k8s/postgres.yaml
	kubectl delete -f deploy/k8s/minio.yaml
	kubectl delete -f deploy/k8s/namespace.yaml
	@echo "Deletion complete"

# 查看 Kubernetes 状态
k8s-status:
	@echo "Kubernetes status:"
	kubectl get all -n nebula-system

# 查看日志
k8s-logs:
	kubectl logs -f deployment/nebula -n nebula-system

# ========================================
# 数据库迁移命令 atlas
# ========================================

DB_ENV=local

# 生成新的migration（对比schema.hcl和当前DB）
# 使用 make db-diff name=init，name就是迁移文件想要取的名字，比如这个得到20251123070704_init.sql
db-diff:
	@echo "Generating migration..."
	@atlas migrate diff $(name) \
		--env $(DB_ENV) \
		--config file://db/atlas.hcl \
		--dev-url "docker://postgres/17-alpine/dev"

# 应用所有待执行的migrations
db-apply:
	@echo "Applying migrations..."
	@atlas migrate apply \
		--env $(DB_ENV) \
		--config file://db/atlas.hcl

# Dry-run（看看会执行什么）
db-plan:
	@atlas migrate apply --env $(DB_ENV) --dry-run

# 查看当前状态
db-status:
	@atlas migrate status --env $(DB_ENV)

# Lint检查（破坏性变更、索引等）
db-lint:
	@atlas migrate lint --env $(DB_ENV)

# 验证schema定义
db-validate:
	@atlas schema validate --env $(DB_ENV)

# 重置数据库（开发环境）
db-reset:
	@echo "Dropping database nebula..."
	@psql postgres://mosia:ttr851217@localhost:5432/postgres -c "DROP DATABASE IF EXISTS nebula;"
	@psql postgres://mosia:ttr851217@localhost:5432/postgres -c "CREATE DATABASE nebula;"
	@echo "Applying all migrations..."
	@atlas migrate apply --env $(DB_ENV)

# 查看schema diff（不生成migration）
db-inspect:
	@atlas schema inspect --env $(DB_ENV)

# 初始化开发环境
dev-init:
	@echo "Initializing development environment..."
	go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
	go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest
	go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest
	go mod download
	@echo "Development environment initialized"

