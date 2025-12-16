package database

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// SaveGame 游戏存档元数据
type SaveGame struct {
	ID          string       `db:"id"`
	Timestamp   time.Time    `db:"timestamp"`
	FileHash    string       `db:"file_hash"`
	StoragePath string       `db:"storage_path"`
	FileName    string       `db:"file_name"`
	FileSize    int64        `db:"file_size"`
	DeviceID    string       `db:"device_id"`
	GameTime    int          `db:"game_time"`
	Notes       string       `db:"notes"`
	CreatedAt   time.Time    `db:"created_at"`
	DeletedAt   sql.NullTime `db:"deleted_at"` // 软删除字段
}

// InsertSaveGame Insert 插入新的存档记录
func (d *Database) InsertSaveGame(ctx context.Context, save *SaveGame) error {
	return d.InsertSaveGameWithTx(ctx, nil, save)
}

// InsertSaveGameWithTx 支持事务的插入
func (d *Database) InsertSaveGameWithTx(ctx context.Context, tx *sql.Tx, save *SaveGame) error {
	query := `
		INSERT INTO save_backups (
			id, timestamp, file_hash, storage_path, file_name,
			file_size, device_id, game_time, notes, created_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, NOW())
		ON CONFLICT (file_hash) DO UPDATE SET
			timestamp = EXCLUDED.timestamp,
			storage_path = EXCLUDED.storage_path,
			file_name = EXCLUDED.file_name,
			file_size = EXCLUDED.file_size,
			device_id = EXCLUDED.device_id,
			game_time = EXCLUDED.game_time,
			notes = EXCLUDED.notes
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

	_, err := executor.ExecContext(ctx, query,
		save.ID,
		save.Timestamp,
		save.FileHash,
		save.StoragePath,
		save.FileName,
		save.FileSize,
		save.DeviceID,
		save.GameTime,
		save.Notes,
	)

	if err != nil {
		return fmt.Errorf("failed to insert save game: %w", err)
	}

	return nil
}

// FindByID 根据 ID 查找存档（只返回未删除的）
func (d *Database) FindSaveGameByID(id string) (*SaveGame, error) {
	var save SaveGame
	query := `
		SELECT id, timestamp, file_hash, storage_path, file_name,
		       file_size, device_id, game_time, notes, created_at, deleted_at
		FROM save_backups
		WHERE id = $1 AND deleted_at IS NULL
	`
	err := d.db.Get(&save, query, id)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("save game not found: %s", id)
		}
		return nil, fmt.Errorf("failed to find save game: %w", err)
	}
	return &save, nil
}

// FindSaveGameByHash FindByHash 根据文件哈希查找存档（用于去重）
func (d *Database) FindSaveGameByHash(hash string) (*SaveGame, error) {
	var save SaveGame
	query := `
		SELECT id, timestamp, file_hash, storage_path, file_name,
		       file_size, device_id, game_time, notes, created_at, deleted_at
		FROM save_backups
		WHERE file_hash = $1 AND deleted_at IS NULL
		LIMIT 1
	`
	err := d.db.Get(&save, query, hash)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("save game not found by hash: %s", hash)
		}
		return nil, fmt.Errorf("failed to find save game by hash: %w", err)
	}
	return &save, nil
}

// ListSaveGames 列出所有存档（只返回未删除的）
func (d *Database) ListSaveGames(limit, offset int) ([]SaveGame, error) {
	var saves []SaveGame
	query := `
		SELECT id, timestamp, file_hash, storage_path, file_name,
		       file_size, device_id, game_time, notes, created_at, deleted_at
		FROM save_backups
		WHERE deleted_at IS NULL
		ORDER BY timestamp DESC
		LIMIT $1 OFFSET $2
	`
	err := d.db.Select(&saves, query, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("failed to list save games: %w", err)
	}
	return saves, nil
}

// ListSaveGamesByDevice 根据设备 ID 列出存档（只返回未删除的）
func (d *Database) ListSaveGamesByDevice(deviceID string, limit, offset int) ([]SaveGame, error) {
	var saves []SaveGame
	query := `
		SELECT id, timestamp, file_hash, storage_path, file_name,
		       file_size, device_id, game_time, notes, created_at, deleted_at
		FROM save_backups
		WHERE device_id = $1 AND deleted_at IS NULL
		ORDER BY timestamp DESC
		LIMIT $2 OFFSET $3
	`
	err := d.db.Select(&saves, query, deviceID, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("failed to list save games by device: %w", err)
	}
	return saves, nil
}

// DeleteSaveGame 软删除存档（设置 deleted_at）
func (d *Database) DeleteSaveGame(id string) error {
	query := `UPDATE save_backups SET deleted_at = NOW() WHERE id = $1 AND deleted_at IS NULL`
	result, err := d.db.Exec(query, id)
	if err != nil {
		return fmt.Errorf("failed to delete save game: %w", err)
	}

	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get affected rows: %w", err)
	}

	if rows == 0 {
		return fmt.Errorf("save game not found or already deleted: %s", id)
	}

	return nil
}

// HardDeleteSaveGame 硬删除存档（真正从数据库删除）
// 警告：此操作不可逆！仅用于清理已软删除的存档
func (d *Database) HardDeleteSaveGame(id string) error {
	query := `DELETE FROM save_backups WHERE id = $1`
	_, err := d.db.Exec(query, id)
	if err != nil {
		return fmt.Errorf("failed to hard delete save game: %w", err)
	}
	return nil
}

// RestoreSaveGame 恢复已软删除的存档
func (d *Database) RestoreSaveGame(id string) error {
	query := `UPDATE save_backups SET deleted_at = NULL WHERE id = $1 AND deleted_at IS NOT NULL`
	result, err := d.db.Exec(query, id)
	if err != nil {
		return fmt.Errorf("failed to restore save game: %w", err)
	}

	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get affected rows: %w", err)
	}

	if rows == 0 {
		return fmt.Errorf("save game not found or not deleted: %s", id)
	}

	return nil
}

// ListDeletedSaveGames 列出已软删除的存档
func (d *Database) ListDeletedSaveGames(deviceID string, limit, offset int) ([]SaveGame, error) {
	var saves []SaveGame
	var query string
	var args []interface{}

	if deviceID != "" {
		query = `
			SELECT id, timestamp, file_hash, storage_path, file_name,
			       file_size, device_id, game_time, notes, created_at, deleted_at
			FROM save_backups
			WHERE device_id = $1 AND deleted_at IS NOT NULL
			ORDER BY deleted_at DESC
			LIMIT $2 OFFSET $3
		`
		args = []interface{}{deviceID, limit, offset}
	} else {
		query = `
			SELECT id, timestamp, file_hash, storage_path, file_name,
			       file_size, device_id, game_time, notes, created_at, deleted_at
			FROM save_backups
			WHERE deleted_at IS NOT NULL
			ORDER BY deleted_at DESC
			LIMIT $1 OFFSET $2
		`
		args = []interface{}{limit, offset}
	}

	err := d.db.Select(&saves, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to list deleted save games: %w", err)
	}
	return saves, nil
}

// CountSaveGamesByDevice 统计设备的存档数量
func (d *Database) CountSaveGamesByDevice(deviceID string) (int64, error) {
	var count int64
	query := `SELECT COUNT(*) FROM save_backups WHERE device_id = $1 AND deleted_at IS NULL`
	err := d.db.Get(&count, query, deviceID)
	if err != nil {
		return 0, fmt.Errorf("failed to count save games: %w", err)
	}
	return count, nil
}

// GetLatestSaveGameByDevice 获取设备的最新存档
func (d *Database) GetLatestSaveGameByDevice(deviceID string) (*SaveGame, error) {
	var save SaveGame
	query := `
		SELECT id, timestamp, file_hash, storage_path, file_name,
		       file_size, device_id, game_time, notes, created_at, deleted_at
		FROM save_backups
		WHERE device_id = $1 AND deleted_at IS NULL
		ORDER BY timestamp DESC
		LIMIT 1
	`
	err := d.db.Get(&save, query, deviceID)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("no save games found for device: %s", deviceID)
		}
		return nil, fmt.Errorf("failed to get latest save game: %w", err)
	}
	return &save, nil
}

// CleanupOldSaveGames 清理旧的软删除存档（超过指定天数）
func (d *Database) CleanupOldSaveGames(ctx context.Context, daysOld int) (int64, error) {
	query := `
		DELETE FROM save_backups
		WHERE deleted_at IS NOT NULL
		  AND deleted_at < NOW() - INTERVAL '$1 days'
	`
	result, err := d.db.ExecContext(ctx, query, daysOld)
	if err != nil {
		return 0, fmt.Errorf("failed to cleanup old save games: %w", err)
	}

	rows, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("failed to get affected rows: %w", err)
	}

	return rows, nil
}
