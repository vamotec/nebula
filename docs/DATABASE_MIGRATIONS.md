# 数据库迁移指南

## 🎯 为什么使用 golang-migrate？

### 生产级数据库迁移的重要性

在代码中直接写 `CREATE TABLE` SQL 有以下问题：

1. ❌ **无版本控制**：无法知道数据库当前在哪个版本
2. ❌ **无法回滚**：出问题只能手动修复
3. ❌ **团队协作困难**：多人开发时容易冲突
4. ❌ **CI/CD 不友好**：无法在部署流水线中自动执行
5. ❌ **无审计记录**：不知道谁在什么时候改了什么

### golang-migrate 的优势

✅ **版本化迁移**：每个迁移都有唯一的版本号
✅ **支持回滚**：每个迁移都有 `up` 和 `down` 文件
✅ **幂等性**：可以安全地多次运行
✅ **原子性**：迁移要么全部成功，要么全部失败
✅ **状态追踪**：自动记录到 `schema_migrations` 表

---

## 📂 迁移文件结构

```
db/migrations/
├── 000001_init_schema.up.sql         # V1: 初始化数据库结构
├── 000001_init_schema.down.sql       # V1 回滚脚本
├── 000002_add_soft_delete.up.sql     # V2: 添加软删除字段
├── 000002_add_soft_delete.down.sql   # V2 回滚脚本
└── 000003_xxx.up.sql                 # V3: 未来的迁移
```

### 文件命名规则

```
{version}_{description}.{direction}.sql

示例：
000001_init_schema.up.sql
  ↓      ↓           ↓
版本号   描述       方向(up/down)
```

---

## 🚀 快速开始

### 1. 安装 migrate CLI 工具

```bash
make install-migrate

# 验证安装
migrate -version
# 输出: v4.19.0
```

### 2. 查看当前迁移状态

```bash
make migrate-version

# 输出示例：
# 2 (表示当前版本是 V2)
```

### 3. 应用所有待执行的迁移

```bash
# 确保本地数据库已启动
make dev-up

# 运行迁移
make migrate-up

# 输出：
# Running database migrations...
# 1/u init_schema (123.45ms)
# 2/u add_soft_delete (45.67ms)
# Migrations completed
```

### 4. 回滚迁移

```bash
# 回滚最后一次迁移
make migrate-down

# 回滚所有迁移（危险！会删除所有表）
make migrate-down-all
```

---

## 📝 创建新的迁移

### 场景：添加用户头像字段

```bash
# 1. 创建迁移文件
make migrate-create
# 提示: Enter migration name: add_user_avatar
# 输出:
#   Created migration files:
#     db/migrations/20250123150405_add_user_avatar.up.sql
#     db/migrations/20250123150405_add_user_avatar.down.sql

# 2. 编辑 up 文件（正向迁移）
vim db/migrations/20250123150405_add_user_avatar.up.sql
```

**up.sql 内容：**
```sql
ALTER TABLE users ADD COLUMN avatar_url TEXT;
CREATE INDEX idx_users_avatar ON users(avatar_url) WHERE avatar_url IS NOT NULL;
```

**down.sql 内容：**
```sql
DROP INDEX IF EXISTS idx_users_avatar;
ALTER TABLE users DROP COLUMN IF EXISTS avatar_url;
```

```bash
# 3. 应用迁移
make migrate-up

# 4. 验证
psql -h localhost -U mosia -d nebula -c "\d users"
```

---

## 🛠️ Makefile 命令详解

| 命令 | 说明 | 示例 |
|------|------|------|
| `make migrate-up` | 应用所有待执行的迁移 | 从 V1 升级到最新版本 |
| `make migrate-down` | 回滚最后一次迁移 | V3 → V2 |
| `make migrate-down-all` | 回滚所有迁移 | V3 → V0（空数据库） |
| `make migrate-version` | 查看当前版本 | 输出: `2` |
| `make migrate-create` | 创建新迁移文件 | 交互式输入名称 |
| `make migrate-force` | 强制设置版本 | 修复 dirty state |

---

## 🔧 常见问题

### Q1: 迁移失败，数据库处于 "dirty" 状态

**错误信息：**
```
Dirty database version 2. Fix and force version.
```

**原因：** 迁移执行到一半失败（如 SQL 语法错误）

**解决方案：**

```bash
# 1. 手动修复数据库问题
psql -h localhost -U mosia -d nebula
# 手动执行或回滚失败的 SQL

# 2. 强制设置版本
make migrate-force
# 提示: Enter version to force: 1

# 3. 重新运行迁移
make migrate-up
```

### Q2: 如何在代码中使用迁移？

**Nebula 自动运行迁移：**

```go
// pkg/storage/database.go:57-96
func (d *Database) runMigrations() error {
    // 创建 database driver
    driver, err := postgres.WithInstance(d.db.DB, &postgres.Config{})

    // 创建 migrate 实例
    m, err := migrate.NewWithDatabaseInstance(
        "file://db/migrations",  // 迁移文件路径
        "database",
        driver,
    )

    // 执行迁移
    if err := m.Up(); err != nil && err != migrate.ErrNoChange {
        return err
    }

    return nil
}
```

**启动时自动迁移：**
```bash
# 运行 Nebula 时会自动执行迁移
make run

# 输出：
# INFO  database migrations completed  {"version": 2}
# INFO  database initialized  {"host": "localhost", "database": "nebula"}
```

### Q3: 迁移文件应该提交到 Git 吗？

**✅ 是的！迁移文件必须提交到 Git**

```bash
git add db/migrations/
git commit -m "feat: add soft delete migration"
git push
```

**原因：**
- 团队成员需要相同的迁移历史
- CI/CD 需要迁移文件来部署
- 迁移文件是数据库 schema 的"源代码"

### Q4: 生产环境如何运行迁移？

**方式 1：自动迁移（推荐）**

Nebula 启动时自动运行迁移（已实现）：

```yaml
# Kubernetes Deployment
spec:
  containers:
  - name: nebula
    image: nebula:v1.0.0
    # 启动时自动运行迁移
```

**方式 2：手动迁移（谨慎）**

```bash
# 在生产环境手动运行
migrate -path db/migrations \
  -database "postgres://user:pass@prod-db:5432/nebula?sslmode=require" \
  up
```

**最佳实践：**
- ✅ 在 staging 环境先测试迁移
- ✅ 备份生产数据库
- ✅ 在低峰期执行迁移
- ✅ 准备好回滚脚本

### Q5: 如何处理大表的 ALTER TABLE？

**问题：** 对几百万行的表添加字段会锁表很久

**解决方案：** 使用 PostgreSQL 的 `CONCURRENTLY` 选项

```sql
-- ❌ 错误：会锁表
CREATE INDEX idx_files_path ON files(path);

-- ✅ 正确：在线创建索引
CREATE INDEX CONCURRENTLY idx_files_path ON files(path);
```

**注意：** `CONCURRENTLY` 不能在事务中使用，需要单独的迁移文件

---

## 📊 迁移状态表

golang-migrate 会自动创建 `schema_migrations` 表：

```sql
-- 查看迁移历史
SELECT * FROM schema_migrations;

-- 输出示例：
-- version | dirty
-- --------|-------
--    2    | false
```

**字段说明：**
- `version`: 当前迁移版本号
- `dirty`: 是否处于不一致状态（`false` 表示正常）

---

## 🎯 最佳实践

### 1. 迁移文件应该小而聚焦

✅ **好的迁移：**
```
000001_init_schema.up.sql          # 初始化表结构
000002_add_soft_delete.up.sql      # 添加软删除
000003_add_user_avatar.up.sql      # 添加用户头像
```

❌ **不好的迁移：**
```
000001_everything.up.sql  # 包含所有修改
```

### 2. 永远不要修改已应用的迁移文件

❌ **错误：** 修改 `000001_init_schema.up.sql`

✅ **正确：** 创建新的迁移文件 `000003_fix_schema.up.sql`

### 3. 测试回滚脚本

```bash
# 应用迁移
make migrate-up

# 立即回滚测试
make migrate-down

# 再次应用
make migrate-up
```

### 4. 使用事务（PostgreSQL 默认支持）

```sql
-- up.sql
BEGIN;

ALTER TABLE files ADD COLUMN new_field TEXT;
CREATE INDEX idx_new_field ON files(new_field);

COMMIT;
```

---

## 🔗 参考资料

- [golang-migrate 官方文档](https://github.com/golang-migrate/migrate)
- [PostgreSQL DDL 最佳实践](https://www.postgresql.org/docs/current/ddl.html)
- [数据库迁移策略](https://martinfowler.com/articles/evodb.html)
