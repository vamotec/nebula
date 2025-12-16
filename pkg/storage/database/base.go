package database

import (
	"embed"
	"errors"
	"fmt"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jmoiron/sqlx"
	_ "github.com/lib/pq"
	"github.com/vamotec/nebula/pkg/config"
	"go.uber.org/zap"
)

type Database struct {
	db     *sqlx.DB
	logger *zap.Logger
}

func NewDatabase(cfg config.DatabaseConfig, logger *zap.Logger) (*Database, error) {
	dsn := fmt.Sprintf(
		"host=%s port=%d user=%s password=%s dbname=%s sslmode=%s",
		cfg.Host, cfg.Port, cfg.User, cfg.Password, cfg.Database, cfg.SSLMode,
	)

	db, err := sqlx.Connect("postgres", dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to database: %w", err)
	}

	// 配置连接池
	db.SetMaxOpenConns(cfg.MaxOpenConns)
	db.SetMaxIdleConns(cfg.MaxIdleConns)
	db.SetConnMaxLifetime(cfg.ConnMaxLifetime)

	database := &Database{
		db:     db,
		logger: logger,
	}

	logger.Info("database initialized",
		zap.String("host", cfg.Host),
		zap.String("database", cfg.Database),
	)

	return database, nil
}

func (d *Database) RunMigrations(migrationsFS embed.FS) error {
	d.logger.Info("Starting database migrations...")

	// 使用 d.db.DB 获取 *sql.DB
	driver, err := postgres.WithInstance(d.db.DB, &postgres.Config{})
	if err != nil {
		return fmt.Errorf("create driver: %w", err)
	}

	source, err := iofs.New(migrationsFS, "migrations")
	if err != nil {
		return fmt.Errorf("load migrations: %w", err)
	}

	m, err := migrate.NewWithInstance("iofs", source, "postgres", driver)
	if err != nil {
		return fmt.Errorf("create migrate: %w", err)
	}

	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("run migrations: %w", err)
	}

	d.logger.Info("✅ Migrations completed")
	return nil
}

// Ping 检查数据库连接
func (d *Database) Ping() error {
	return d.db.Ping()
}

// Close 关闭数据库连接
func (d *Database) Close() error {
	return d.db.Close()
}
