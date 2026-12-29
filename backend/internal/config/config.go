// Package config loads and validates application configuration from
// environment variables (12-Factor). Every setting has a single source of
// truth in the environment; no config files are parsed here.
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	mysqlDriver "github.com/go-sql-driver/mysql"
)

const (
	EnvDevelopment = "development"
	EnvProduction  = "production"
)

// Config is the validated runtime configuration for the backend process.
type Config struct {
	AppEnv          string
	HTTPAddr        string
	MySQLDSN        string
	Redis           RedisConfig
	Qdrant          QdrantConfig
	Minio           MinioConfig
	JWTSecret       string
	AccessTokenTTL  time.Duration
	RefreshTokenTTL time.Duration
	// ModelConfigEncKey is the decoded 32-byte AES-256-GCM key used to
	// encrypt model provider API keys at rest.
	ModelConfigEncKey    []byte
	Wechat               WechatConfig
	Engine               EngineConfig
	RateLimit            RateLimitConfig
	DocWorkers           int
	HTTPNodeAllowPrivate bool
	CORSAllowedOrigins   []string
}

// RedisConfig holds Redis connection settings.
type RedisConfig struct {
	Addr     string
	Password string
	DB       int
}

// QdrantConfig holds Qdrant connection settings.
type QdrantConfig struct {
	URL    string
	APIKey string
}

// MinioConfig holds MinIO / S3-compatible object storage settings.
type MinioConfig struct {
	Endpoint  string
	AccessKey string
	SecretKey string
	Bucket    string
	UseSSL    bool
}

// WechatConfig holds WeChat mini-program credentials (optional for now).
type WechatConfig struct {
	AppID  string
	Secret string
}

// EngineConfig holds workflow engine execution settings.
type EngineConfig struct {
	Workers        int
	RunParallelism int
	RunTimeout     time.Duration
}

// RateLimitConfig holds request rate limit settings.
type RateLimitConfig struct {
	LoginMaxAttempts  int
	LoginWindow       time.Duration
	MaxConcurrentRuns int
	DailyRuns         int
}

// Load reads configuration from the process environment.
func Load() (Config, error) {
	return LoadFrom(os.Getenv)
}

// LoadFrom reads configuration through getenv and validates every field.
// All validation errors are collected and returned together so that a
// misconfigured deployment fails once with the complete list.
func LoadFrom(getenv func(string) string) (Config, error) {
	var errs []error
	fail := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf(format, args...))
	}
	raw := func(key string) string { return getenv(key) }
	trimmed := func(key string) string { return strings.TrimSpace(getenv(key)) }

	var cfg Config

	cfg.AppEnv = trimmed("APP_ENV")
	if cfg.AppEnv == "" {
		cfg.AppEnv = EnvDevelopment
	}
	if cfg.AppEnv != EnvDevelopment && cfg.AppEnv != EnvProduction {
		fail("APP_ENV must be %q or %q", EnvDevelopment, EnvProduction)
	}

	cfg.HTTPAddr = trimmed("HTTP_ADDR")
	if cfg.HTTPAddr == "" {
		cfg.HTTPAddr = ":8080"
	}
	if err := validateHostPort(cfg.HTTPAddr); err != nil {
		fail("HTTP_ADDR is invalid: %v", err)
	}

	// MySQL: required, must parse as a DSN and carry a database name.
	dsn := trimmed("MYSQL_DSN")
	if dsn == "" {
		fail("MYSQL_DSN is required")
	} else if normalized, err := normalizeMySQLDSN(dsn); err != nil {
		fail("MYSQL_DSN is invalid: %v", err)
	} else {
		cfg.MySQLDSN = normalized
	}

	// Redis: address required, password optional, DB defaults to 0.
	redisAddr := trimmed("REDIS_ADDR")
	if redisAddr == "" {
		fail("REDIS_ADDR is required")
	} else if err := validateHostPort(redisAddr); err != nil {
		fail("REDIS_ADDR is invalid: %v", err)
	} else {
		cfg.Redis.Addr = redisAddr
	}
	cfg.Redis.Password = raw("REDIS_PASSWORD")
	cfg.Redis.DB = parseInt(&errs, "REDIS_DB", trimmed("REDIS_DB"), 0, 0, 15)

	// Qdrant.
	cfg.Qdrant.URL = trimmed("QDRANT_URL")
	if cfg.Qdrant.URL == "" {
		cfg.Qdrant.URL = "http://127.0.0.1:6333"
	}
	if normalized, err := validateBaseURL(cfg.Qdrant.URL); err != nil {
		fail("QDRANT_URL is invalid: %v", err)
	} else {
		cfg.Qdrant.URL = normalized
	}
	cfg.Qdrant.APIKey = raw("QDRANT_API_KEY")

	// MinIO: endpoint and bucket have defaults; credentials are required so
	// that no secret ever lives in code.
	cfg.Minio.Endpoint = trimmed("MINIO_ENDPOINT")
	if cfg.Minio.Endpoint == "" {
		cfg.Minio.Endpoint = "127.0.0.1:9000"
	}
	if strings.Contains(cfg.Minio.Endpoint, "://") {
		fail("MINIO_ENDPOINT must be host:port without a scheme")
	} else if err := validateHostPort(cfg.Minio.Endpoint); err != nil {
		fail("MINIO_ENDPOINT is invalid: %v", err)
	}
	cfg.Minio.AccessKey = trimmed("MINIO_ACCESS_KEY")
	if cfg.Minio.AccessKey == "" {
		fail("MINIO_ACCESS_KEY is required")
	}
	cfg.Minio.SecretKey = trimmed("MINIO_SECRET_KEY")
	if cfg.Minio.SecretKey == "" {
		fail("MINIO_SECRET_KEY is required")
	}
	cfg.Minio.Bucket = trimmed("MINIO_BUCKET")
	if cfg.Minio.Bucket == "" {
		cfg.Minio.Bucket = "flowpilot-kb"
	}
	if err := validateBucketName(cfg.Minio.Bucket); err != nil {
		fail("MINIO_BUCKET is invalid: %v", err)
	}
	cfg.Minio.UseSSL = parseBool(&errs, "MINIO_USE_SSL", trimmed("MINIO_USE_SSL"), false)

	// Secrets.
	cfg.JWTSecret = raw("JWT_SECRET")
	if cfg.JWTSecret == "" {
		fail("JWT_SECRET is required")
	} else if len(cfg.JWTSecret) < 32 {
		fail("JWT_SECRET must be at least 32 bytes")
	}

	cfg.AccessTokenTTL = parseDuration(&errs, "ACCESS_TOKEN_TTL", trimmed("ACCESS_TOKEN_TTL"), 30*time.Minute)
	cfg.RefreshTokenTTL = parseDuration(&errs, "REFRESH_TOKEN_TTL", trimmed("REFRESH_TOKEN_TTL"), 336*time.Hour)

	encKey := trimmed("MODEL_CONFIG_ENC_KEY")
	if encKey == "" {
		fail("MODEL_CONFIG_ENC_KEY is required")
	} else if key, err := parseEncKey(encKey); err != nil {
		fail("MODEL_CONFIG_ENC_KEY is invalid: %v", err)
	} else {
		cfg.ModelConfigEncKey = key
	}

	// WeChat credentials are optional, but must be configured as a pair.
	cfg.Wechat.AppID = trimmed("WECHAT_APPID")
	cfg.Wechat.Secret = trimmed("WECHAT_SECRET")
	if (cfg.Wechat.AppID == "") != (cfg.Wechat.Secret == "") {
		fail("WECHAT_APPID and WECHAT_SECRET must be set together")
	}

	// Engine.
	cfg.Engine.Workers = parseInt(&errs, "ENGINE_WORKERS", trimmed("ENGINE_WORKERS"), 4, 1, 64)
	cfg.Engine.RunParallelism = parseInt(&errs, "ENGINE_RUN_PARALLELISM", trimmed("ENGINE_RUN_PARALLELISM"), 4, 1, 32)
	runTimeoutMs := parseInt(&errs, "ENGINE_RUN_TIMEOUT_MS", trimmed("ENGINE_RUN_TIMEOUT_MS"), 600000, 1000, 3600000)
	cfg.Engine.RunTimeout = time.Duration(runTimeoutMs) * time.Millisecond

	cfg.DocWorkers = parseInt(&errs, "DOC_WORKERS", trimmed("DOC_WORKERS"), 2, 1, 32)
	cfg.HTTPNodeAllowPrivate = parseBool(&errs, "HTTP_NODE_ALLOW_PRIVATE", trimmed("HTTP_NODE_ALLOW_PRIVATE"), false)

	// Rate limits.
	cfg.RateLimit.LoginMaxAttempts = parseInt(&errs, "RATE_LIMIT_LOGIN_MAX_ATTEMPTS", trimmed("RATE_LIMIT_LOGIN_MAX_ATTEMPTS"), 5, 1, 100)
	cfg.RateLimit.LoginWindow = parseDuration(&errs, "RATE_LIMIT_LOGIN_WINDOW", trimmed("RATE_LIMIT_LOGIN_WINDOW"), 5*time.Minute)
	cfg.RateLimit.MaxConcurrentRuns = parseInt(&errs, "RATE_LIMIT_MAX_CONCURRENT_RUNS", trimmed("RATE_LIMIT_MAX_CONCURRENT_RUNS"), 2, 1, 1000)
	cfg.RateLimit.DailyRuns = parseInt(&errs, "RATE_LIMIT_DAILY_RUNS", trimmed("RATE_LIMIT_DAILY_RUNS"), 200, 1, 1000000)

	// CORS.
	corsRaw := trimmed("CORS_ALLOWED_ORIGINS")
	if corsRaw == "" {
		corsRaw = "http://localhost:5173"
	}
	origins, err := parseCORSOrigins(corsRaw)
	if err != nil {
		fail("CORS_ALLOWED_ORIGINS is invalid: %v", err)
	} else {
		cfg.CORSAllowedOrigins = origins
	}

	if len(errs) > 0 {
		return Config{}, fmt.Errorf("invalid configuration: %w", errors.Join(errs...))
	}
	return cfg, nil
}

func validateHostPort(addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("want host:port: %w", err)
	}
	if host != "" && !isValidHost(host) {
		return errors.New("invalid host")
	}
	if port == "" {
		return errors.New("missing port")
	}
	p, err := strconv.Atoi(port)
	if err != nil || p < 1 || p > 65535 {
		return errors.New("port must be 1-65535")
	}
	return nil
}

func isValidHost(host string) bool {
	if net.ParseIP(host) != nil {
		return true
	}
	for _, r := range host {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '.':
		default:
			return false
		}
	}
	return host != ""
}

// normalizeMySQLDSN validates the DSN and forces the settings the backend
// relies on: parseTime=true (DATETIME -> time.Time) and UTC session times.
func normalizeMySQLDSN(dsn string) (string, error) {
	parsed, err := mysqlDriver.ParseDSN(dsn)
	if err != nil {
		return "", errors.New("malformed DSN")
	}
	if parsed.DBName == "" {
		return "", errors.New("database name is required")
	}
	parsed.ParseTime = true
	parsed.Loc = time.UTC
	return parsed.FormatDSN(), nil
}

func validateBaseURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", errors.New("malformed URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", errors.New("scheme must be http or https")
	}
	if u.Host == "" {
		return "", errors.New("host is required")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("must not contain query or fragment")
	}
	if u.Path != "" && u.Path != "/" {
		return "", errors.New("must not contain a path")
	}
	return u.Scheme + "://" + u.Host, nil
}

func validateBucketName(name string) error {
	if len(name) < 3 || len(name) > 63 {
		return errors.New("length must be 3-63")
	}
	for i, r := range name {
		ok := r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '.'
		if !ok {
			return errors.New("only lowercase letters, digits, '-' and '.' are allowed")
		}
		if (i == 0 || i == len(name)-1) && !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
			return errors.New("must start and end with a letter or digit")
		}
	}
	return nil
}

func parseEncKey(encoded string) ([]byte, error) {
	key, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		key, err = base64.RawStdEncoding.DecodeString(encoded)
		if err != nil {
			return nil, errors.New("must be base64 encoded")
		}
	}
	if len(key) != 32 {
		return nil, fmt.Errorf("must decode to 32 bytes, got %d", len(key))
	}
	return key, nil
}

func parseInt(errs *[]error, name, raw string, def, min, max int) int {
	if raw == "" {
		return def
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		*errs = append(*errs, fmt.Errorf("%s must be an integer", name))
		return def
	}
	if v < min || v > max {
		*errs = append(*errs, fmt.Errorf("%s must be between %d and %d", name, min, max))
		return def
	}
	return v
}

func parseBool(errs *[]error, name, raw string, def bool) bool {
	if raw == "" {
		return def
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		*errs = append(*errs, fmt.Errorf("%s must be true or false", name))
		return def
	}
	return v
}

func parseDuration(errs *[]error, name, raw string, def time.Duration) time.Duration {
	if raw == "" {
		return def
	}
	v, err := time.ParseDuration(raw)
	if err != nil {
		*errs = append(*errs, fmt.Errorf("%s must be a duration such as 30m or 336h", name))
		return def
	}
	if v <= 0 {
		*errs = append(*errs, fmt.Errorf("%s must be positive", name))
		return def
	}
	return v
}

func parseCORSOrigins(raw string) ([]string, error) {
	parts := strings.Split(raw, ",")
	seen := make(map[string]struct{}, len(parts))
	origins := make([]string, 0, len(parts))
	for _, part := range parts {
		origin := strings.TrimSpace(part)
		if origin == "" {
			continue
		}
		u, err := url.Parse(origin)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, fmt.Errorf("%q is not a valid origin", origin)
		}
		if (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
			return nil, fmt.Errorf("%q must be scheme://host[:port] without path", origin)
		}
		normalized := u.Scheme + "://" + u.Host
		if _, ok := seen[normalized]; ok {
			continue
		}
		seen[normalized] = struct{}{}
		origins = append(origins, normalized)
	}
	if len(origins) == 0 {
		return nil, errors.New("at least one origin is required")
	}
	return origins, nil
}
