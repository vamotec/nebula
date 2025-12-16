# Nebula 架构设计文档 v2.0

> 基于云端部署的生产架构（2024年更新）

## 目录

- [1. 架构概览](#1-架构概览)
- [2. 技术栈](#2-技术栈)
- [3. 服务职责](#3-服务职责)
- [4. 认证与授权](#4-认证与授权)
- [5. 数据流](#5-数据流)
- [6. 部署方案](#6-部署方案)

---

## 1. 架构概览

### 1.1 整体架构图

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

### 1.2 架构演进说明

**v1 架构（废弃）**：
- Nebula 部署在 GPU 计算中心内网
- 使用本地 MinIO 存储
- Neuro 作为反向代理和认证网关

**v2 架构（当前）**：
- ✅ Nebula 部署在公有云（靠近 Backblaze B2）
- ✅ 使用 Backblaze B2 云存储（低成本）
- ✅ Nebula 自己实现 JWT 认证（HS256）
- ✅ Neuro 专注于实例调度（不再是网关）
- ✅ 服务职责清晰分离

**变更原因**：
1. **存储性能**：Nebula 和 B2 在同一云区域，内网访问速度快
2. **成本优化**：Backblaze B2 比 AWS S3 便宜 4 倍
3. **职责分离**：每个服务专注自己的核心功能
4. **简化架构**：减少不必要的代理层

---

## 2. 技术栈

### 2.1 服务技术栈

| 服务 | 语言/框架 | 部署位置 | 职责 |
|------|----------|---------|------|
| **Nexus** | Scala | 公有云 | 统一管理、用户认证 |
| **Nebula** | Go | 公有云 | 存储服务、协作引擎 |
| **Neuro** | FastAPI (Python) | Lambda Labs | 实例调度、资源管理 |
| **Isaac Sim** | Omniverse | Lambda Labs | 机器人仿真 |

### 2.2 存储技术栈

| 组件 | 技术 | 说明 |
|------|------|------|
| **对象存储** | Backblaze B2 | S3 兼容 API，低成本 |
| **关系数据库** | PostgreSQL 15 | 文件元数据、项目、权限 |
| **缓存/锁** | Redis 7 | 热数据缓存、分布式锁 |
| **数据库迁移** | Atlas | Schema 版本管理 |

### 2.3 Backblaze B2 vs MinIO

| 对比项 | Backblaze B2 | MinIO (v1) |
|-------|-------------|-----------|
| **部署** | 托管服务（零运维） | 自建（需 4+ 节点） |
| **成本** | $0.005/GB/月存储<br>$0.01/GB下载 | 硬件成本 + 运维 |
| **可靠性** | 99.9% SLA | 需要自己保证 |
| **扩展性** | 无限扩展 | 需要扩容硬件 |
| **带宽** | 高速 | 受限于机房带宽 |
| **适用场景** | **生产环境（推荐）** | 开发/测试 |

**成本对比**（1TB 存储，1TB/月下载）：
```
Backblaze B2:
  - 存储: 1000 GB × $0.005 = $5/月
  - 下载: 1000 GB × $0.01 = $10/月
  - 总计: $15/月 × 12 = $180/年

MinIO (自建 4 节点):
  - 硬件: $8,800（一次性）
  - 运维: $200/月 × 12 = $2,400/年
  - 第一年总成本: $11,200

B2 更便宜，且零运维！
```

---

## 3. 服务职责

### 3.1 Nexus（统一管理层）

**部署位置**：公有云（Scala 应用）

**核心职责**：
- ✅ 用户认证（登录/注册）
- ✅ JWT token 签发（HS256 算法）
- ✅ 项目管理（创建/删除/配置）
- ✅ 用户权限管理（项目成员/角色）
- ✅ Web UI 前端入口
- ✅ 计算中心路由（调度到哪个 Lambda Labs 区域）

**提供的认证信息**：
```json
{
  "user_id": "alice",
  "roles": ["admin", "developer"],
  "projects": ["proj-123", "proj-456"],
  "permissions": {
    "proj-123": ["read", "write", "delete"]
  },
  "exp": 1703001234
}
```

---

### 3.2 Nebula（存储与协作层）

**部署位置**：公有云（靠近 Backblaze B2）

**核心职责**：
- ✅ **认证**：验证 Nexus 签发的 JWT token（HS256，共享密钥）
- ✅ **授权**：基于项目的权限检查
- ✅ **文件管理**：上传/下载/复制/移动/删除
- ✅ **版本控制**：USD 文件历史版本
- ✅ **协作引擎**：多用户实时编辑 USD 场景
- ✅ **Nucleus 兼容**：支持 Isaac Sim 通过 `omni://` 协议访问
- ✅ **WebSocket**：实时推送 Delta 变更

**对外接口**：
- **HTTP REST API** (`/omni/*`)：供 Isaac Sim 调用
- **WebSocket** (`/ws`)：供 Web 前端实时协作
- **gRPC**（可选）：供 Neuro 调用文件服务

**不负责**：
- ❌ 用户注册/登录（由 Nexus 负责）
- ❌ GPU 实例调度（由 Neuro 负责）

---

### 3.3 Neuro（实例调度层）

**部署位置**：Lambda Labs GPU 计算中心

**核心职责**：
- ✅ Isaac Sim 实例生命周期管理
- ✅ GPU 资源调度和分配
- ✅ 训练任务编排
- ✅ 容器健康监控

**不负责**：
- ❌ 文件存储（由 Nebula 负责）
- ❌ 用户认证（由 Nexus 负责）
- ❌ 反向代理（直接访问 Nebula）

---

## 4. 认证与授权

### 4.1 JWT 认证流程

```
1. 用户登录 Nexus
   ┌─────────────┐
   │  用户输入   │
   │  账号/密码  │
   └──────┬──────┘
          │
          ▼
   ┌─────────────┐
   │   Nexus     │  验证账号密码
   │  认证服务   │  ────────────▶ PostgreSQL
   └──────┬──────┘
          │
          │  签发 JWT token (HS256)
          │  密钥: shared_secret_key
          ▼
   ┌─────────────────────────────┐
   │ JWT Token                    │
   │ {                            │
   │   "user_id": "alice",        │
   │   "roles": ["developer"],    │
   │   "projects": ["proj-123"],  │
   │   "exp": 1703001234          │
   │ }                            │
   └──────┬──────────────────────┘
          │
          │  返回给客户端
          ▼

2. 客户端访问 Nebula
   ┌─────────────┐
   │  Web 前端   │  Authorization: Bearer <jwt_token>
   │  Isaac Sim  │  ────────────────────────────────▶
   └─────────────┘
                                                      │
                                                      ▼
                                               ┌─────────────┐
                                               │   Nebula    │
                                               │  JWT 验证   │
                                               └──────┬──────┘
                                                      │
                   验证签名（使用共享密钥）            │
                   提取 payload (user_id, projects)  │
                   检查 exp 是否过期                 │
                                                      │
                                                      ▼
                   ┌─────────────┐         ┌─────────────────┐
                   │  权限检查   │────────▶│  访问资源       │
                   │  (RBAC)     │         │  (Backblaze B2) │
                   └─────────────┘         └─────────────────┘
```

### 4.2 JWT 配置（HS256）

**算法**：HS256（HMAC with SHA-256）

**密钥管理**：
```yaml
# Nexus 配置 (application.conf)
jwt {
  secret = "your-shared-secret-key-min-32-chars"
  issuer = "nexus"
  expiration = 86400  # 24小时
}

# Nebula 配置 (theme/theme.yaml)
auth:
  jwt:
    algorithm: HS256
    secret: "your-shared-secret-key-min-32-chars"  # 与 Nexus 相同
    issuer: "nexus"
```

**Token 内容**：
```json
{
  "iss": "nexus",
  "sub": "alice",
  "user_id": "alice",
  "roles": ["developer"],
  "projects": ["proj-123"],
  "permissions": {
    "proj-123": {
      "read": true,
      "write": true,
      "delete": false
    }
  },
  "iat": 1703000000,
  "exp": 1703086400
}
```

### 4.3 权限模型（基于项目）

```
项目（Project）
  ├─ 成员（Members）
  │   ├─ alice (owner)      → 全部权限
  │   ├─ bob (member)       → 读写权限
  │   └─ charlie (viewer)   → 只读权限
  │
  └─ 文件（Files）
      ├─ /projects/proj-123/scene.usd
      ├─ /projects/proj-123/assets/robot.usd
      └─ /projects/proj-123/data/training.json

权限检查逻辑：
  1. 提取 JWT 中的 projects 和 permissions
  2. 检查文件路径是否属于用户的项目
  3. 检查操作是否被允许（read/write/delete）
```

**角色定义**（可扩展）：

| 角色 | 读 | 写 | 删除 | 管理成员 | 说明 |
|------|---|---|-----|---------|------|
| **owner** | ✅ | ✅ | ✅ | ✅ | 项目所有者 |
| **admin** | ✅ | ✅ | ✅ | ✅ | 管理员 |
| **developer** | ✅ | ✅ | ❌ | ❌ | 开发者 |
| **viewer** | ✅ | ❌ | ❌ | ❌ | 访客 |

### 4.4 WebSocket 认证

WebSocket 无法使用 HTTP Header，使用两种方式：

**方案 1：Query 参数**（推荐）
```javascript
const token = localStorage.getItem('jwt_token');
const ws = new WebSocket(`wss://nebula.example.com/ws?token=${token}`);
```

**方案 2：首条消息**
```javascript
const ws = new WebSocket('wss://nebula.example.com/ws');

ws.onopen = () => {
  // 连接后立即发送认证消息
  ws.send(JSON.stringify({
    type: 'auth',
    token: localStorage.getItem('jwt_token')
  }));
};
```

---

## 5. 数据流

### 5.1 文件上传流程

```
Web 前端 / Isaac Sim
       │
       │  1. POST /omni/upload?path=/proj-123/scene.usd
       │     Authorization: Bearer <jwt_token>
       ▼
┌─────────────────┐
│  Nebula         │
│  JWT Middleware │  2. 验证 JWT 签名
└────────┬────────┘     提取 user_id, projects
         │
         │  3. 权限检查：用户是否有 proj-123 的写权限？
         ▼
┌─────────────────┐
│ Permission      │
│ Check           │  4. 检查通过
└────────┬────────┘
         │
         │  5. 流式上传文件
         ▼
┌─────────────────┐
│ Backblaze B2    │  6. 存储文件，返回 ETag/VersionID
└────────┬────────┘
         │
         │  7. 保存元数据
         ▼
┌─────────────────┐
│ PostgreSQL      │  8. 记录文件信息、版本、所属项目
└────────┬────────┘
         │
         │  9. 返回成功响应
         ▼
     客户端
```

### 5.2 实时协作流程

```
Web 前端 A                    Nebula                     Web 前端 B
    │                           │                            │
    ├─ 1. POST /omni/open ─────▶│                            │
    │   (创建会话)               │                            │
    │                           ├─ 2. CreateSession          │
    │◀── 3. 返回 session_id ────┤    分配 user_layers        │
    │                           │                            │
    ├─ 4. WS连接 + JWT ─────────▶│◀─── 5. WS连接 + JWT ─────┤
    │                           │    验证 token               │
    │                           │                            │
    ├─ 6. 编辑 /World/Cube ────▶│                            │
    │   {delta: {...}}          │                            │
    │                           ├─ 7. ApplyDelta             │
    │                           │    检查锁权限               │
    │                           │    更新 user_a.usd         │
    │                           │                            │
    │                           ├─ 8. 广播 Delta ───────────▶│
    │                           │                            │
    │                           │◀─── 9. 编辑 /World/Light ─┤
    │◀── 10. 推送 Delta ────────┤                            │
```

### 5.3 Isaac Sim 访问流程

```
Isaac Sim Container (Lambda Labs)
       │
       │  omni://nebula.example.com/proj-123/scene.usd
       ▼
┌─────────────────┐
│ Omniverse       │  解析 omni:// URL
│ Client Library  │  ────────────────────────▶
└─────────┬───────┘
          │
          │  HTTP GET /omni/stat?path=/proj-123/scene.usd
          │  Authorization: Bearer <jwt_token>
          ▼
    ┌─────────────┐
    │  Nebula     │  验证 JWT → 权限检查 → 返回文件信息
    └──────┬──────┘
           │
           │  HTTP GET /omni/download?path=/proj-123/scene.usd
           ▼
    ┌─────────────┐
    │ Backblaze B2│  流式下载文件
    └──────┬──────┘
           │
           │  返回文件内容
           ▼
   Isaac Sim 加载场景
```

---

## 6. 部署方案

### 6.1 Nebula 部署（云端）

**推荐云服务商**：
- ✅ AWS (us-west region)
- ✅ DigitalOcean
- ✅ Linode/Akamai
- ✅ Hetzner

**容器化部署**：

```yaml
# docker-compose.yml
version: '3.8'

services:
  nebula:
    image: nebula:latest
    ports:
      - "8080:8080"  # HTTP API
      - "50051:50051"  # gRPC (可选)
    environment:
      - B2_APPLICATION_KEY_ID=${B2_KEY_ID}
      - B2_APPLICATION_KEY=${B2_KEY}
      - B2_BUCKET_NAME=nebula-usd-files
      - DB_HOST=postgres
      - DB_PASSWORD=${DB_PASSWORD}
      - REDIS_HOST=redis
      - JWT_SECRET=${JWT_SECRET}  # 与 Nexus 相同
    depends_on:
      - postgres
      - redis

  postgres:
    image: postgres:15
    environment:
      - POSTGRES_DB=nebula
      - POSTGRES_PASSWORD=${DB_PASSWORD}
    volumes:
      - postgres_data:/var/lib/postgresql/data

  redis:
    image: redis:7-alpine
    volumes:
      - redis_data:/data

volumes:
  postgres_data:
  redis_data:
```

### 6.2 Backblaze B2 配置

```bash
# 1. 创建 Bucket
b2 create-bucket nebula-usd-files allPrivate

# 2. 创建应用密钥（限定到特定 bucket）
b2 create-key --bucket nebula-usd-files nebula-app-key \
  listBuckets,listFiles,readFiles,writeFiles,deleteFiles

# 3. 配置到 Nebula
export B2_APPLICATION_KEY_ID=<key_id>
export B2_APPLICATION_KEY=<application_key>
export B2_BUCKET_NAME=nebula-usd-files
```

### 6.3 网络配置

```
[域名解析]
nebula.example.com  →  CloudFlare (CDN + DDoS 防护)
                    →  云服务器公网 IP

[防火墙规则]
- 允许: 443 (HTTPS)
- 允许: 8080 (HTTP API，可选反向代理)
- 禁止: 50051 (gRPC，仅内网)
- 禁止: 5432 (PostgreSQL)
- 禁止: 6379 (Redis)

[SSL 证书]
使用 Let's Encrypt 自动续期
```

### 6.4 监控与日志

```yaml
# Prometheus 监控指标
http_requests_total{method="POST",endpoint="/omni/upload",status="200"}
http_request_duration_seconds{endpoint="/omni/download"}
jwt_validation_failures_total
project_permission_checks_total{result="allowed|denied"}

# 日志聚合（推荐工具）
- Grafana Loki (轻量)
- ELK Stack (全功能)
- CloudWatch Logs (AWS)
```

---

## 7. 与 v1 架构对比

| 对比项 | v1（内网部署） | v2（云端部署） |
|-------|---------------|---------------|
| **Nebula 位置** | GPU 计算中心 | 公有云 |
| **存储** | MinIO（自建） | Backblaze B2（托管） |
| **认证** | Neuro 代理 | Nebula 自己验证 JWT |
| **Neuro 角色** | 网关 + 认证 | 纯实例调度 |
| **存储性能** | 受限于内网带宽 | 云内网高速 |
| **运维成本** | 高（需管理存储集群） | 低（托管服务） |
| **扩展性** | 需扩容硬件 | 无限扩展 |
| **适用场景** | 开发/测试 | **生产环境** |

---

## 8. 下一步实施

### 8.1 当前任务：JWT 认证 + 权限管理

**实施内容**：
1. ✅ JWT 验证中间件（HTTP/WebSocket/gRPC）
2. ✅ 从 JWT 提取用户信息
3. ✅ 基于项目的权限检查
4. ✅ 权限拒绝统一错误处理

### 8.2 后续任务（优先级排序）

1. **Backblaze B2 适配**（P0）
   - 抽象存储接口
   - 实现 B2 适配器
   - 保持与 MinIO 兼容（开发环境）

2. **集成测试**（P0）
   - 端到端测试（上传→下载→协作）
   - JWT 认证测试
   - 权限控制测试

3. **性能优化**（P1）
   - Redis 缓存（文件元数据）
   - 连接池优化
   - 监控指标

4. **生产部署**（P1）
   - Docker 镜像
   - CI/CD 流水线
   - 监控告警

---

## 附录

### A. 配置文件示例

```yaml
# theme/theme.yaml
server:
  http_port: 8080
  grpc_port: 50051

storage:
  type: "backblaze-b2"  # 或 "minio"（开发环境）
  backblaze:
    key_id: "${B2_APPLICATION_KEY_ID}"
    application_key: "${B2_APPLICATION_KEY}"
    bucket: "nebula-usd-files"
    endpoint: "s3.us-west-002.backblazeb2.com"
  # minio:  # 开发环境
  #   endpoint: "localhost:9000"
  #   access_key: "minioadmin"
  #   secret_key: "minioadmin"
  #   bucket: "usd-files"
  #   use_ssl: false

database:
  host: "localhost"
  port: 5432
  database: "nebula"
  user: "nebula"
  password: "${DB_PASSWORD}"
  max_open_conns: 25
  max_idle_conns: 5

redis:
  host: "localhost"
  port: 6379
  password: "${REDIS_PASSWORD}"
  db: 0

auth:
  jwt:
    algorithm: "HS256"
    secret: "${JWT_SECRET}"  # 与 Nexus 相同
    issuer: "nexus"
    audience: "nebula"

permissions:
  # 权限模型配置
  roles:
    owner: ["read", "write", "delete", "manage"]
    admin: ["read", "write", "delete", "manage"]
    developer: ["read", "write"]
    viewer: ["read"]
```

### B. 环境变量

```bash
# 存储配置
export B2_APPLICATION_KEY_ID="your-key-id"
export B2_APPLICATION_KEY="your-application-key"

# 数据库配置
export DB_PASSWORD="secure-password"
export REDIS_PASSWORD="redis-password"

# JWT 配置（与 Nexus 相同）
export JWT_SECRET="your-shared-secret-min-32-chars"

# 日志级别
export LOG_LEVEL="info"  # debug|info|warn|error
```

---

**文档版本**：v2.0
**最后更新**：2024-12
**状态**：当前生产架构
