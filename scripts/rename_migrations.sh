#!/bin/bash
# 文件名: prepare_migrations.sh

set -e  # 出错时退出

ATLAS_DIR="db/migrations"
MIGRATE_DIR="cmd/nebula/migrations"

# 创建目标目录
mkdir -p "$MIGRATE_DIR"

# 获取当前最大版本号
max_version=0
for file in "$MIGRATE_DIR"/[0-9]*.up.sql; do
    if [[ -f "$file" ]]; then
        version=$(basename "$file" | grep -oE '^[0-9]+')
        if [[ $version -gt $max_version ]]; then
            max_version=$version
        fi
    fi
done

echo "📊 Current max migration version: $max_version"

# 获取已处理的 Atlas 文件列表（通过 checksum 或文件名）
# 创建追踪文件
TRACK_FILE="$MIGRATE_DIR/.atlas_processed"
touch "$TRACK_FILE"

counter=$((max_version + 1))
new_count=0

# 遍历 Atlas 迁移文件（按时间戳排序）
for file in "$ATLAS_DIR"/[0-9]*.sql; do
    if [[ -f "$file" ]]; then
        filename=$(basename "$file")

        # 检查是否已处理
        if grep -q "^$filename$" "$TRACK_FILE"; then
            echo "⏭️  Skipping already processed: $filename"
            continue
        fi

        # 生成新文件
        new_up=$(printf "%s/%06d_atlas_migration.up.sql" "$MIGRATE_DIR" $counter)
        new_down=$(printf "%s/%06d_atlas_migration.down.sql" "$MIGRATE_DIR" $counter)

        # 复制文件
        cp "$file" "$new_up"
        touch "$new_down"

        # 记录到追踪文件
        echo "$filename" >> "$TRACK_FILE"

        echo "✅ Added: $filename -> $(basename $new_up)"

        counter=$((counter + 1))
        new_count=$((new_count + 1))
    fi
done

if [[ $new_count -eq 0 ]]; then
    echo "✨ No new migrations to process"
else
    echo "✅ Processed $new_count new migration(s)"
fi

echo "📦 Total migrations: $((counter - 1))"