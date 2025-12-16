package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// FileMetadata 文件元数据
type FileMetadata struct {
	ID          string         `db:"id"`
	Path        string         `db:"path"`
	Size        int64          `db:"size"`
	ContentType string         `db:"content_type"`
	ChecksumMD5 string         `db:"checksum_md5"`
	Version     int            `db:"version"`
	ProjectID   string         `db:"project_id"`
	CreatedAt   time.Time      `db:"created_at"`
	ModifiedAt  time.Time      `db:"modified_at"`
	IsUSDFile   bool           `db:"is_usd_file"`
	References  sql.NullString `db:"references"`
	LayerStack  sql.NullString `db:"layer_stack"`
	Metadata    sql.NullString `db:"metadata"`
	DeletedAt   sql.NullTime   `db:"deleted_at"` // 软删除字段
}

// SaveFileMetadata 保存文件元数据
func (d *Database) SaveFileMetadata(ctx context.Context, meta *FileMetadata) error {
	return d.SaveFileMetadataWithTx(ctx, nil, meta)
}

// SaveFileMetadataWithTx 支持事务的保存
func (d *Database) SaveFileMetadataWithTx(ctx context.Context, tx *sql.Tx, meta *FileMetadata) error {
	// 序列化 JSON 字段
	referencesJSON, err := json.Marshal(meta.References)
	if err != nil {
		return fmt.Errorf("failed to marshal references: %w", err)
	}

	layerStackJSON, err := json.Marshal(meta.LayerStack)
	if err != nil {
		return fmt.Errorf("failed to marshal layer_stack: %w", err)
	}

	metadataJSON, err := json.Marshal(meta.Metadata)
	if err != nil {
		return fmt.Errorf("failed to marshal metadata: %w", err)
	}

	query := `
        INSERT INTO files (
            id, path, size, content_type, checksum_md5, 
            version, project_id, is_usd_file, 
            refer, layer_stack, metadata,
            created_at, modified_at
        )
        VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, NOW(), NOW())
        ON CONFLICT (id) DO UPDATE SET
            path = EXCLUDED.path,
            size = EXCLUDED.size,
            content_type = EXCLUDED.content_type,
            checksum_md5 = EXCLUDED.checksum_md5,
            version = EXCLUDED.version,
            is_usd_file = EXCLUDED.is_usd_file,
            refer = EXCLUDED.refer,
            layer_stack = EXCLUDED.layer_stack,
            metadata = EXCLUDED.metadata,
            modified_at = NOW()
    `

	// 选择执行器
	var executor interface {
		ExecContext(context.Context, string, ...interface{}) (sql.Result, error)
	}
	if tx != nil {
		executor = tx
	} else {
		executor = d.db
	}

	_, err = executor.ExecContext(ctx, query,
		meta.ID, meta.Path, meta.Size, meta.ContentType, meta.ChecksumMD5,
		meta.Version, meta.ProjectID, meta.IsUSDFile,
		referencesJSON, layerStackJSON, metadataJSON,
	)

	if err != nil {
		return fmt.Errorf("failed to save file metadata: %w", err)
	}

	return nil
}

// GetFileMetadata 获取文件元数据（只返回未删除的文件）
func (d *Database) GetFileMetadata(fileID string) (*FileMetadata, error) {
	var meta FileMetadata
	err := d.db.Get(&meta, "SELECT * FROM files WHERE id = $1 AND deleted_at IS NULL", fileID)
	if err != nil {
		return nil, err
	}
	return &meta, nil
}

// GetFileMetadataByPath 按路径获取文件元数据（只返回未删除的文件）
func (d *Database) GetFileMetadataByPath(path string) (*FileMetadata, error) {
	var meta FileMetadata
	err := d.db.Get(&meta, "SELECT * FROM files WHERE path = $1 AND deleted_at IS NULL", path)
	if err != nil {
		return nil, err
	}
	return &meta, nil
}

// ListFiles 列出文件（只返回未删除的文件）
func (d *Database) ListFiles(projectID string, limit, offset int) ([]FileMetadata, error) {
	var files []FileMetadata
	err := d.db.Select(&files, `
		SELECT * FROM files
		WHERE project_id = $1 AND deleted_at IS NULL
		ORDER BY modified_at DESC
		LIMIT $2 OFFSET $3
	`, projectID, limit, offset)
	return files, err
}

// ListFilesByPathPrefix 按路径前缀列出文件（只返回未删除的文件）
func (d *Database) ListFilesByPathPrefix(pathPrefix string, limit, offset int) ([]FileMetadata, error) {
	var files []FileMetadata
	// 使用 LIKE 查询路径前缀，确保前缀以 / 结尾以避免部分匹配
	if pathPrefix != "/" && !strings.HasSuffix(pathPrefix, "/") {
		pathPrefix = pathPrefix + "/"
	}
	err := d.db.Select(&files, `
		SELECT * FROM files
		WHERE (path LIKE $1 OR path = $2) AND deleted_at IS NULL
		ORDER BY path ASC
		LIMIT $3 OFFSET $4
	`, pathPrefix+"%", strings.TrimSuffix(pathPrefix, "/"), limit, offset)
	return files, err
}

// DeleteFile 软删除文件元数据（设置 deleted_at）
func (d *Database) DeleteFile(fileID string) error {
	_, err := d.db.Exec("UPDATE files SET deleted_at = NOW() WHERE id = $1 AND deleted_at IS NULL", fileID)
	return err
}

// HardDeleteFile 硬删除文件元数据（真正从数据库删除）
// 警告：此操作不可逆！仅用于清理已软删除的文件
func (d *Database) HardDeleteFile(fileID string) error {
	_, err := d.db.Exec("DELETE FROM files WHERE id = $1", fileID)
	return err
}

// RestoreFile 恢复已软删除的文件
func (d *Database) RestoreFile(fileID string) error {
	_, err := d.db.Exec("UPDATE files SET deleted_at = NULL WHERE id = $1 AND deleted_at IS NOT NULL", fileID)
	return err
}

// ListDeletedFiles 列出已软删除的文件
func (d *Database) ListDeletedFiles(projectID string, limit, offset int) ([]FileMetadata, error) {
	var files []FileMetadata
	err := d.db.Select(&files, `
		SELECT * FROM files
		WHERE project_id = $1 AND deleted_at IS NOT NULL
		ORDER BY deleted_at DESC
		LIMIT $2 OFFSET $3
	`, projectID, limit, offset)
	return files, err
}

// FileVersion 文件版本
type FileVersion struct {
	ID        int       `db:"id"`
	FileID    string    `db:"file_id"`
	VersionID string    `db:"version_id"`
	CreatedAt time.Time `db:"created_at"`
	Author    string    `db:"author"`
	Size      int64     `db:"size"`
	Checksum  string    `db:"checksum"`
}

// SaveFileVersion 保存文件版本记录
func (d *Database) SaveFileVersion(ctx context.Context, version *FileVersion) error {
	query := `
		INSERT INTO file_versions (file_id, version_id, created_at, author, size, checksum)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (file_id, version_id) DO NOTHING
	`
	_, err := d.db.ExecContext(ctx, query,
		version.FileID, version.VersionID, version.CreatedAt,
		version.Author, version.Size, version.Checksum,
	)
	if err != nil {
		return fmt.Errorf("failed to save file version: %w", err)
	}
	return nil
}

// ListFileVersions 列出文件的所有版本
func (d *Database) ListFileVersions(fileID string, limit int) ([]FileVersion, error) {
	var versions []FileVersion
	query := `
		SELECT id, file_id, version_id, created_at, author, size, checksum
		FROM file_versions
		WHERE file_id = $1
		ORDER BY created_at DESC
		LIMIT $2
	`
	err := d.db.Select(&versions, query, fileID, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to list file versions: %w", err)
	}
	return versions, nil
}
