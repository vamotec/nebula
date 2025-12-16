# 多阶段构建 Dockerfile

# 阶段 1: 构建 Go 二进制文件
FROM golang:1.25-alpine AS builder

# 安装必要的构建工具
RUN apk add --no-cache git make protobuf-dev

WORKDIR /app

# 复制 go mod 文件并下载依赖（利用 Docker 缓存）
COPY go.mod go.sum ./
RUN go mod download

# 复制源代码
COPY . .

# 生成 protobuf 代码
RUN go install google.golang.org/protobuf/cmd/protoc-gen-go@latest && \
    go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest

# 设置 PATH
ENV PATH="${PATH}:/go/bin"

# 生成 proto 文件（如果需要）
# RUN protoc --go_out=. --go-grpc_out=. proto/*.proto

# 编译
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build \
    -ldflags="-w -s" \
    -o nebula \
    ./cmd/nebula

# 阶段 2: 运行时镜像
FROM python:3.11-slim

# 安装运行时依赖
RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates \
    && rm -rf /var/lib/apt/lists/*

# 安装 USD Python 库
RUN pip install --no-cache-dir usd-core

WORKDIR /app

# 从构建阶段复制二进制文件
COPY --from=builder /app/nebula /app/nebula

# 复制 Python 脚本
COPY scripts/ /app/scripts/

# 复制配置文件模板
COPY config/ /app/config/

# 赋予执行权限
RUN chmod +x /app/nebula

# 创建非 root 用户
RUN useradd -r -u 1000 -s /bin/bash nebula && \
    chown -R nebula:nebula /app

USER nebula

# 暴露端口
EXPOSE 8080 50051

# 健康检查
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD wget --no-verbose --tries=1 --spider http://localhost:8080/health || exit 1

# 启动服务
ENTRYPOINT ["/app/nebula"]
