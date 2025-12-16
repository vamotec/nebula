# Nebula 本地开发指南

## 🎯 配置系统详解

### Go 配置加载优先级

Nebula 使用 [Viper](https://github.com/spf13/viper) 管理配置，优先级如下：

```
环境变量 (最高)
    ↓
config/local.yaml (本地开发)
    ↓
config/config.yaml (生产环境)
    ↓
默认值 (代码中定义)
```

### 配置文件说明

| 文件 | 用途 | Git 追踪 |
|------|------|---------|
| `config/config.yaml` | 生产环境配置（K8s） | ✅ 是 |
| `config/local.yaml` | 本地开发配置 | ❌ 否（在 .gitignore） |
| `.env` | 环境变量（可选） | ❌ 否（在 .gitignore） |
| `.env.example` | 环境变量模板 | ✅ 是 |

---

## 🚀 快速开始

### 1. 创建本地配置

```bash
# 本地配置文件已经创建在 theme/theme.local.yaml
# 你可以直接编辑里面的值

# (可选) 如果你习惯用 .env 文件
cp .env .env
# 编辑 .env 文件中的值
```

### 2. 启动依赖服务

使用 Docker Compose 启动 PostgreSQL、MinIO、Redis：

```bash
# 启动所有依赖
docker-compose up -d

# 查看服务状态
docker-compose ps

# 查看日志
docker-compose logs -f
```

**访问服务**：
- MinIO Console: http://localhost:9001 (用户名/密码: minioadmin/minioadmin)
- PostgreSQL: localhost:5432 (用户名/密码: nebula/nebula123)
- Redis: localhost:6379

### 3. 初始化数据库

```bash
# 方式 1: 让 Nebula 自动创建表（首次运行时）
go run cmd/nebula/main.go

# 方式 2: 手动初始化（可选）
psql -h localhost -U nebula -d nebula -f scripts/init_db.sql
```

### 4. 运行 Nebula

```bash
# 直接运行
go run cmd/nebula/main.go

# 或使用 Makefile
make run
```

---

## 🔧 配置详解

### 方式 1: 使用 YAML 文件（推荐）

编辑 `config/local.yaml`：

```yaml
database:
  host: "localhost"
  port: 5432
  database: "nebula"
  user: "nebula"
  password: "nebula123"
```

### 方式 2: 使用环境变量

环境变量会**覆盖** YAML 文件中的配置。

#### 命名规则

Viper 的环境变量命名规则：`嵌套字段用下划线连接，全部大写`

```yaml
# theme.yaml
database:
  host: "localhost"
  port: 5432
```

对应的环境变量：
```bash
DATABASE_HOST=localhost
DATABASE_PORT=5432
```

#### 使用方式

**方式 2a: 命令行设置**

```bash
# Linux/Mac
export DATABASE_HOST=localhost
export DATABASE_PASSWORD=mypassword
go run cmd/nebula/main.go

# Windows PowerShell
$env:DATABASE_HOST="localhost"
$env:DATABASE_PASSWORD="mypassword"
go run cmd/nebula/main.go
```

**方式 2b: .env 文件（需要加载工具）**

虽然 Viper 不会自动读取 `.env` 文件，但你可以使用以下工具：

```bash
# 安装 godotenv 命令行工具
go install github.com/joho/godotenv/cmd/godotenv@latest

# 使用 .env 文件运行
godotenv -f .env go run cmd/nebula/main.go

# 或者在代码中加载（见下方）
```

---

## 📝 代码中如何读取配置

### 示例 1: 在 main.go 中加载配置

```go
// cmd/nebula/main.go
package main

import (
    "log"
    "github.com/vamotec/nebula/pkg/config"
    "github.com/vamotec/nebula/pkg/storage"
)

func main() {
    // 1. 加载配置
    cfg, err := config.Load()
    if err != nil {
        log.Fatalf("Failed to load config: %v", err)
    }

    // 2. 使用配置初始化数据库
    db, err := storage.NewDatabase(cfg.Database, logger)
    if err != nil {
        log.Fatalf("Failed to connect database: %v", err)
    }
    defer db.Close()

    // 3. 配置已自动连接！
    log.Println("Database connected successfully!")
}
```

### 示例 2: 数据库连接详解

```go
// pkg/storage/database.go:19-51
func NewDatabase(cfg config.DatabaseConfig, logger *zap.Logger) (*Database, error) {
    // 1. 构建 DSN (Data Source Name)
    dsn := fmt.Sprintf(
        "host=%s port=%d user=%s password=%s dbname=%s sslmode=%s",
        cfg.Host,         // 从配置读取
        cfg.Port,         // 从配置读取
        cfg.User,         // 从配置读取
        cfg.Password,     // 从配置读取（敏感信息！）
        cfg.Database,     // 从配置读取
        cfg.SSLMode,      // 从配置读取
    )

    // 2. 连接数据库
    db, err := sqlx.Connect("database", dsn)
    if err != nil {
        return nil, fmt.Errorf("failed to connect to database: %w", err)
    }

    // 3. 配置连接池
    db.SetMaxOpenConns(cfg.MaxOpenConns)
    db.SetMaxIdleConns(cfg.MaxIdleConns)
    db.SetConnMaxLifetime(cfg.ConnMaxLifetime)

    // 4. 返回连接
    return &Database{
        db:     db,
        logger: logger,
    }, nil
}
```

---

## 🐛 常见问题

### Q1: 配置文件没找到

**错误信息**：
```
failed to read config: Config File "config" Not Found
```

**解决方案**：
```bash
# 检查配置文件位置
ls theme/

# 确保至少有一个配置文件存在
# theme/theme.local.yaml (本地开发)
# 或 theme/theme.yaml (生产环境)
```

### Q2: 数据库连接失败

**错误信息**：
```
failed to connect to database: dial tcp [::1]:5432: connect: connection refused
```

**解决方案**：
```bash
# 1. 检查 PostgreSQL 是否运行
docker-compose ps

# 2. 检查配置中的 host 和 port
cat theme/theme.local.yaml | grep -A 5 database

# 3. 测试连接
psql -h localhost -U nebula -d nebula
```

### Q3: MinIO 认证失败

**错误信息**：
```
The Access Key Id you provided does not exist in our records
```

**解决方案**：
```bash
# 检查 MinIO 配置
cat theme/theme.local.yaml | grep -A 5 minio

# 默认凭据
# access_key_id: minioadmin
# secret_access_key: minioadmin
```

### Q4: 环境变量不生效

**场景**：设置了 `export DATABASE_PASSWORD=xxx`，但还是用的 YAML 中的值

**原因**：Viper 的 `AutomaticEnv()` 需要准确匹配字段名

**解决**：
```bash
# ❌ 错误：字段名不匹配
export DB_PASS=xxx

# ✅ 正确：完整路径，下划线分隔
export DATABASE_PASSWORD=xxx

# 验证环境变量
env | grep DATABASE
```

---

## 🎯 生产环境配置

### Kubernetes 部署

在 K8s 中，敏感信息通过 **Secret** 注入：

```yaml
# deploy/k8s/nebula.yaml
apiVersion: v1
kind: Secret
metadata:
  name: nebula-secrets
type: Opaque
stringData:
  MINIO_ACCESS_KEY: "production-key"
  MINIO_SECRET_KEY: "production-secret"
  DB_PASSWORD: "production-db-password"
  REDIS_PASSWORD: "production-redis-password"
---
apiVersion: apps/v1
kind: Deployment
spec:
  template:
    spec:
      containers:
      - name: nebula
        envFrom:
        - secretRef:
            name: nebula-secrets
        volumeMounts:
        - name: theme
          mountPath: /etc/nebula
      volumes:
      - name: theme
        configMap:
          name: nebula-theme  # 包含 theme.yaml
```

工作流程：
1. K8s 从 Secret 注入环境变量
2. K8s 从 ConfigMap 挂载 `config.yaml`
3. Nebula 启动时，环境变量覆盖 YAML 中的敏感字段

---

## 📚 延伸阅读

- [Viper 官方文档](https://github.com/spf13/viper)
- [12-Factor App: Config](https://12factor.net/config)
- [Go 最佳实践：配置管理](https://peter.bourgon.org/go-best-practices-2016/#configuration)
