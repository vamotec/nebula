package config

import (
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/joho/godotenv"
	"github.com/spf13/viper"
)

type Config struct {
	Server   ServerConfig   `mapstructure:"server"`
	MinIO    MinIOConfig    `mapstructure:"minio"`
	Database DatabaseConfig `mapstructure:"database"`
	Redis    RedisConfig    `mapstructure:"redis"`
	Sync     SyncConfig     `mapstructure:"sync"`
	Collab   CollabConfig   `mapstructure:"collab"`
	JWT      JWTConfig      `mapstructure:"jwt"`
	Logging  LoggingConfig  `mapstructure:"logging"`
}

type ServerConfig struct {
	HTTPPort int `mapstructure:"http_port"`
	GRPCPort int `mapstructure:"grpc_port"`
}

type MinIOConfig struct {
	Endpoint        string `mapstructure:"endpoint"`
	AccessKeyID     string `mapstructure:"access_key_id"`
	SecretAccessKey string `mapstructure:"secret_access_key"`
	Bucket          string `mapstructure:"bucket"`
	UseSSL          bool   `mapstructure:"use_ssl"`
	Region          string `mapstructure:"region"`
}

type DatabaseConfig struct {
	Host            string        `mapstructure:"host"`
	Port            int           `mapstructure:"port"`
	Database        string        `mapstructure:"database"`
	User            string        `mapstructure:"user"`
	Password        string        `mapstructure:"password"`
	SSLMode         string        `mapstructure:"ssl_mode"`
	MaxOpenConns    int           `mapstructure:"max_open_conns"`
	MaxIdleConns    int           `mapstructure:"max_idle_conns"`
	ConnMaxLifetime time.Duration `mapstructure:"conn_max_lifetime"`
}

type RedisConfig struct {
	Address  string `mapstructure:"address"`
	Password string `mapstructure:"password"`
	DB       int    `mapstructure:"db"`
}

type SyncConfig struct {
	CenterID string       `mapstructure:"center_id"`
	Peers    []PeerConfig `mapstructure:"peers"`
	Workers  int          `mapstructure:"workers"`
}

type PeerConfig struct {
	ID       string `mapstructure:"id"`
	Endpoint string `mapstructure:"endpoint"`
	Enabled  bool   `mapstructure:"enabled"`
}

type CollabConfig struct {
	MaxSessions    int           `mapstructure:"max_sessions"`
	SessionTimeout time.Duration `mapstructure:"session_timeout"`
	LockTTL        time.Duration `mapstructure:"lock_ttl"`
}

type JWTConfig struct {
	Secret   string `mapstructure:"secret"`   // JWT 签名密钥（与 Nexus 共享）
	Issuer   string `mapstructure:"issuer"`   // JWT 签发者
	Audience string `mapstructure:"audience"` // JWT 受众
}

type LoggingConfig struct {
	Level  string `mapstructure:"level"`
	Format string `mapstructure:"format"`
}

func Load() (*Config, error) {
	viper.SetConfigName("config")
	viper.SetConfigType("yaml")
	viper.AddConfigPath("./config")
	viper.AddConfigPath("/etc/nebula")
	viper.AddConfigPath(".")

	// 设置默认值
	setDefaults()

	// 环境变量覆盖
	viper.AutomaticEnv()
	viper.SetEnvPrefix("NEBULA") // 用于直接覆盖的环境变量
	viper.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))

	// 加载 .env 文件
	if os.Getenv("ENV") != "production" {
		if err := godotenv.Load(); err != nil {
			log.Println("No .env file found")
		}
	}

	if err := viper.ReadInConfig(); err != nil {
		return nil, fmt.Errorf("failed to read config: %w", err)
	}

	//// 🔥 手动展开环境变量（Viper 有时候需要这个）
	//for _, key := range viper.AllKeys() {
	//	value := viper.GetString(key)
	//	viper.Set(key, os.ExpandEnv(value))
	//}
	// 🔥 手动绑定常用的环境变量（确保优先级）
	bindEnvVariables()

	var config Config
	if err := viper.Unmarshal(&config); err != nil {
		return nil, fmt.Errorf("failed to unmarshal config: %w", err)
	}

	// 验证配置
	if err := validate(&config); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}

	return &config, nil
}

func setDefaults() {
	// Server
	viper.SetDefault("server.http_port", 8080)
	viper.SetDefault("server.grpc_port", 50051)

	// MinIO
	viper.SetDefault("minio.endpoint", "localhost:9000")
	viper.SetDefault("minio.bucket", "usd-files")
	viper.SetDefault("minio.use_ssl", false)
	viper.SetDefault("minio.region", "us-east-1")

	// Database
	viper.SetDefault("database.host", "localhost")
	viper.SetDefault("database.port", 5432)
	viper.SetDefault("database.database", "nebula")
	viper.SetDefault("database.user", "nebula")
	viper.SetDefault("database.ssl_mode", "disable")
	viper.SetDefault("database.max_open_conns", 25)
	viper.SetDefault("database.max_idle_conns", 5)
	viper.SetDefault("database.conn_max_lifetime", 5*time.Minute)

	// Redis
	viper.SetDefault("redis.address", "localhost:6379")
	viper.SetDefault("redis.db", 0)

	// Sync
	viper.SetDefault("sync.workers", 4)

	// Collab
	viper.SetDefault("collab.max_sessions", 1000)
	viper.SetDefault("collab.session_timeout", 3600*time.Second)
	viper.SetDefault("collab.lock_ttl", 30*time.Second)

	// JWT
	viper.SetDefault("jwt.issuer", "nexus")
	viper.SetDefault("jwt.audience", "nebula")

	// Logging
	viper.SetDefault("logging.level", "info")
	viper.SetDefault("logging.format", "json")
}

// 🔥 手动绑定环境变量（确保环境变量优先）
func bindEnvVariables() {
	// Database
	_ = viper.BindEnv("database.host", "DATABASE_HOST")
	_ = viper.BindEnv("database.port", "DATABASE_PORT")
	_ = viper.BindEnv("database.database", "DATABASE_NAME")
	_ = viper.BindEnv("database.user", "DB_USER")
	_ = viper.BindEnv("database.password", "DB_PASSWORD")
	_ = viper.BindEnv("database.ssl_mode", "DB_SSL_MODE")

	// MinIO
	_ = viper.BindEnv("minio.endpoint", "MINIO_ENDPOINT")
	_ = viper.BindEnv("minio.access_key_id", "MINIO_ACCESS_KEY")
	_ = viper.BindEnv("minio.secret_access_key", "MINIO_SECRET_KEY")
	_ = viper.BindEnv("minio.bucket", "MINIO_BUCKET")
	_ = viper.BindEnv("minio.use_ssl", "MINIO_USE_SSL")

	// Redis
	_ = viper.BindEnv("redis.address", "REDIS_ADDRESS")
	_ = viper.BindEnv("redis.password", "REDIS_PASSWORD")
	_ = viper.BindEnv("redis.db", "REDIS_DB")

	// JWT
	_ = viper.BindEnv("jwt.secret", "JWT_SECRET")
	_ = viper.BindEnv("jwt.issuer", "JWT_ISSUER")
	_ = viper.BindEnv("jwt.audience", "JWT_AUDIENCE")

	// Server
	_ = viper.BindEnv("server.http_port", "HTTP_PORT")
	_ = viper.BindEnv("server.grpc_port", "GRPC_PORT")

	// Logging
	_ = viper.BindEnv("logging.level", "LOG_LEVEL")
}

func validate(cfg *Config) error {
	if cfg.MinIO.Endpoint == "" {
		return fmt.Errorf("minio.endpoint is required")
	}
	if cfg.MinIO.AccessKeyID == "" {
		return fmt.Errorf("minio.access_key_id is required")
	}
	if cfg.MinIO.SecretAccessKey == "" {
		return fmt.Errorf("minio.secret_access_key is required")
	}
	if cfg.Database.Host == "" {
		return fmt.Errorf("database.host is required")
	}
	if cfg.JWT.Secret == "" {
		return fmt.Errorf("jwt.secret is required")
	}
	if cfg.JWT.Issuer == "" {
		return fmt.Errorf("jwt.issuer is required")
	}
	return nil
}
