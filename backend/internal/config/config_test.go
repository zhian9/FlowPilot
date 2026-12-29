package config

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	mysqlDriver "github.com/go-sql-driver/mysql"
)

func validEnv() map[string]string {
	return map[string]string{
		"MYSQL_DSN":            "flowpilot:flowpilot_dev@tcp(127.0.0.1:3306)/flowpilot?charset=utf8mb4",
		"REDIS_ADDR":           "127.0.0.1:6379",
		"JWT_SECRET":           strings.Repeat("s", 32),
		"MODEL_CONFIG_ENC_KEY": base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)),
		"MINIO_ACCESS_KEY":     "flowpilot",
		"MINIO_SECRET_KEY":     "flowpilot_minio_dev",
	}
}

func envFunc(env map[string]string) func(string) string {
	return func(key string) string { return env[key] }
}

func TestLoadFromDefaults(t *testing.T) {
	t.Parallel()
	cfg, err := LoadFrom(envFunc(validEnv()))
	if err != nil {
		t.Fatalf("LoadFrom() error = %v", err)
	}

	if cfg.AppEnv != EnvDevelopment {
		t.Errorf("AppEnv = %q, want %q", cfg.AppEnv, EnvDevelopment)
	}
	if cfg.HTTPAddr != ":8080" {
		t.Errorf("HTTPAddr = %q, want :8080", cfg.HTTPAddr)
	}
	parsedDSN, err := mysqlDriver.ParseDSN(cfg.MySQLDSN)
	if err != nil {
		t.Fatalf("normalized MySQLDSN does not parse: %v", err)
	}
	if !parsedDSN.ParseTime || parsedDSN.Loc != time.UTC {
		t.Errorf("MySQLDSN = %q, want parseTime=true and loc=UTC", cfg.MySQLDSN)
	}
	if cfg.Redis.DB != 0 || cfg.Redis.Password != "" {
		t.Errorf("Redis = %+v, want zero defaults", cfg.Redis)
	}
	if cfg.Qdrant.URL != "http://127.0.0.1:6333" {
		t.Errorf("Qdrant.URL = %q", cfg.Qdrant.URL)
	}
	if cfg.Minio.Endpoint != "127.0.0.1:9000" || cfg.Minio.Bucket != "flowpilot-kb" || cfg.Minio.UseSSL {
		t.Errorf("Minio = %+v, want endpoint/bucket defaults and UseSSL=false", cfg.Minio)
	}
	if cfg.AccessTokenTTL != 30*time.Minute {
		t.Errorf("AccessTokenTTL = %v, want 30m", cfg.AccessTokenTTL)
	}
	if cfg.RefreshTokenTTL != 336*time.Hour {
		t.Errorf("RefreshTokenTTL = %v, want 336h", cfg.RefreshTokenTTL)
	}
	if len(cfg.ModelConfigEncKey) != 32 || cfg.ModelConfigEncKey[0] != 7 {
		t.Errorf("ModelConfigEncKey = %v, want 32 bytes of 7", cfg.ModelConfigEncKey)
	}
	if cfg.Engine.Workers != 4 || cfg.Engine.RunParallelism != 4 {
		t.Errorf("Engine = %+v, want workers=4 parallelism=4", cfg.Engine)
	}
	if cfg.Engine.RunTimeout != 600*time.Second {
		t.Errorf("Engine.RunTimeout = %v, want 600s", cfg.Engine.RunTimeout)
	}
	if cfg.DocWorkers != 2 {
		t.Errorf("DocWorkers = %d, want 2", cfg.DocWorkers)
	}
	if cfg.HTTPNodeAllowPrivate {
		t.Error("HTTPNodeAllowPrivate = true, want false")
	}
	if cfg.RateLimit.LoginMaxAttempts != 5 || cfg.RateLimit.LoginWindow != 5*time.Minute {
		t.Errorf("RateLimit login = %+v, want 5 attempts / 5m", cfg.RateLimit)
	}
	if cfg.RateLimit.MaxConcurrentRuns != 2 || cfg.RateLimit.DailyRuns != 200 {
		t.Errorf("RateLimit runs = %+v, want 2 concurrent / 200 daily", cfg.RateLimit)
	}
	if len(cfg.CORSAllowedOrigins) != 1 || cfg.CORSAllowedOrigins[0] != "http://localhost:5173" {
		t.Errorf("CORSAllowedOrigins = %v", cfg.CORSAllowedOrigins)
	}
}

func TestLoadFromCustomValues(t *testing.T) {
	t.Parallel()
	env := validEnv()
	env["APP_ENV"] = "production"
	env["HTTP_ADDR"] = "127.0.0.1:9090"
	env["REDIS_PASSWORD"] = "redis-pass"
	env["REDIS_DB"] = "3"
	env["QDRANT_URL"] = "https://qdrant.example.com:6333/"
	env["QDRANT_API_KEY"] = "qdrant-key"
	env["MINIO_ENDPOINT"] = "minio.example.com:9000"
	env["MINIO_BUCKET"] = "my-bucket"
	env["MINIO_USE_SSL"] = "true"
	env["ACCESS_TOKEN_TTL"] = "15m"
	env["REFRESH_TOKEN_TTL"] = "24h"
	env["WECHAT_APPID"] = "wx123"
	env["WECHAT_SECRET"] = "wxsecret"
	env["ENGINE_WORKERS"] = "8"
	env["ENGINE_RUN_PARALLELISM"] = "2"
	env["ENGINE_RUN_TIMEOUT_MS"] = "30000"
	env["DOC_WORKERS"] = "1"
	env["HTTP_NODE_ALLOW_PRIVATE"] = "true"
	env["CORS_ALLOWED_ORIGINS"] = "https://app.example.com, https://app.example.com, http://localhost:5173"
	env["RATE_LIMIT_LOGIN_MAX_ATTEMPTS"] = "10"
	env["RATE_LIMIT_LOGIN_WINDOW"] = "10m"
	env["RATE_LIMIT_MAX_CONCURRENT_RUNS"] = "3"
	env["RATE_LIMIT_DAILY_RUNS"] = "500"

	cfg, err := LoadFrom(envFunc(env))
	if err != nil {
		t.Fatalf("LoadFrom() error = %v", err)
	}

	if cfg.AppEnv != EnvProduction || cfg.HTTPAddr != "127.0.0.1:9090" {
		t.Errorf("AppEnv/HTTPAddr = %q/%q", cfg.AppEnv, cfg.HTTPAddr)
	}
	if cfg.Redis.Password != "redis-pass" || cfg.Redis.DB != 3 {
		t.Errorf("Redis = %+v", cfg.Redis)
	}
	if cfg.Qdrant.URL != "https://qdrant.example.com:6333" || cfg.Qdrant.APIKey != "qdrant-key" {
		t.Errorf("Qdrant = %+v", cfg.Qdrant)
	}
	if cfg.Minio.Endpoint != "minio.example.com:9000" || cfg.Minio.Bucket != "my-bucket" || !cfg.Minio.UseSSL {
		t.Errorf("Minio = %+v", cfg.Minio)
	}
	if cfg.AccessTokenTTL != 15*time.Minute || cfg.RefreshTokenTTL != 24*time.Hour {
		t.Errorf("TTLs = %v/%v", cfg.AccessTokenTTL, cfg.RefreshTokenTTL)
	}
	if cfg.Wechat.AppID != "wx123" || cfg.Wechat.Secret != "wxsecret" {
		t.Errorf("Wechat = %+v", cfg.Wechat)
	}
	if cfg.Engine.Workers != 8 || cfg.Engine.RunParallelism != 2 || cfg.Engine.RunTimeout != 30*time.Second {
		t.Errorf("Engine = %+v", cfg.Engine)
	}
	if cfg.DocWorkers != 1 || !cfg.HTTPNodeAllowPrivate {
		t.Errorf("DocWorkers=%d HTTPNodeAllowPrivate=%v", cfg.DocWorkers, cfg.HTTPNodeAllowPrivate)
	}
	if cfg.RateLimit.LoginMaxAttempts != 10 || cfg.RateLimit.LoginWindow != 10*time.Minute {
		t.Errorf("RateLimit.Login = %d/%v", cfg.RateLimit.LoginMaxAttempts, cfg.RateLimit.LoginWindow)
	}
	if cfg.RateLimit.MaxConcurrentRuns != 3 || cfg.RateLimit.DailyRuns != 500 {
		t.Errorf("RateLimit runs = %+v", cfg.RateLimit)
	}
	wantOrigins := []string{"https://app.example.com", "http://localhost:5173"}
	if len(cfg.CORSAllowedOrigins) != len(wantOrigins) {
		t.Fatalf("CORSAllowedOrigins = %v, want %v", cfg.CORSAllowedOrigins, wantOrigins)
	}
	for i := range wantOrigins {
		if cfg.CORSAllowedOrigins[i] != wantOrigins[i] {
			t.Errorf("CORSAllowedOrigins[%d] = %q, want %q", i, cfg.CORSAllowedOrigins[i], wantOrigins[i])
		}
	}
}

func TestLoadFromInvalid(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		mutate  func(env map[string]string)
		wantErr string
	}{
		{name: "missing mysql dsn", mutate: func(e map[string]string) { delete(e, "MYSQL_DSN") }, wantErr: "MYSQL_DSN is required"},
		{name: "malformed mysql dsn", mutate: func(e map[string]string) { e["MYSQL_DSN"] = "not a dsn" }, wantErr: "MYSQL_DSN is invalid"},
		{name: "mysql dsn without database", mutate: func(e map[string]string) { e["MYSQL_DSN"] = "user:pass@tcp(127.0.0.1:3306)/" }, wantErr: "database name is required"},
		{name: "missing redis addr", mutate: func(e map[string]string) { delete(e, "REDIS_ADDR") }, wantErr: "REDIS_ADDR is required"},
		{name: "malformed redis addr", mutate: func(e map[string]string) { e["REDIS_ADDR"] = "localhost" }, wantErr: "REDIS_ADDR is invalid"},
		{name: "redis db out of range", mutate: func(e map[string]string) { e["REDIS_DB"] = "16" }, wantErr: "REDIS_DB must be between 0 and 15"},
		{name: "missing jwt secret", mutate: func(e map[string]string) { delete(e, "JWT_SECRET") }, wantErr: "JWT_SECRET is required"},
		{name: "short jwt secret", mutate: func(e map[string]string) { e["JWT_SECRET"] = strings.Repeat("s", 31) }, wantErr: "JWT_SECRET must be at least 32 bytes"},
		{name: "missing enc key", mutate: func(e map[string]string) { delete(e, "MODEL_CONFIG_ENC_KEY") }, wantErr: "MODEL_CONFIG_ENC_KEY is required"},
		{name: "enc key not base64", mutate: func(e map[string]string) { e["MODEL_CONFIG_ENC_KEY"] = "not-base64!!" }, wantErr: "MODEL_CONFIG_ENC_KEY is invalid"},
		{name: "enc key wrong length", mutate: func(e map[string]string) {
			e["MODEL_CONFIG_ENC_KEY"] = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 16))
		}, wantErr: "must decode to 32 bytes"},
		{name: "missing minio access key", mutate: func(e map[string]string) { delete(e, "MINIO_ACCESS_KEY") }, wantErr: "MINIO_ACCESS_KEY is required"},
		{name: "missing minio secret key", mutate: func(e map[string]string) { delete(e, "MINIO_SECRET_KEY") }, wantErr: "MINIO_SECRET_KEY is required"},
		{name: "invalid app env", mutate: func(e map[string]string) { e["APP_ENV"] = "staging" }, wantErr: "APP_ENV must be"},
		{name: "invalid http addr", mutate: func(e map[string]string) { e["HTTP_ADDR"] = "8080" }, wantErr: "HTTP_ADDR is invalid"},
		{name: "invalid qdrant url scheme", mutate: func(e map[string]string) { e["QDRANT_URL"] = "ftp://127.0.0.1:6333" }, wantErr: "QDRANT_URL is invalid"},
		{name: "qdrant url with path", mutate: func(e map[string]string) { e["QDRANT_URL"] = "http://127.0.0.1:6333/dashboard" }, wantErr: "QDRANT_URL is invalid"},
		{name: "minio endpoint with scheme", mutate: func(e map[string]string) { e["MINIO_ENDPOINT"] = "http://127.0.0.1:9000" }, wantErr: "MINIO_ENDPOINT must be host:port"},
		{name: "invalid minio bucket", mutate: func(e map[string]string) { e["MINIO_BUCKET"] = "Bad_Bucket" }, wantErr: "MINIO_BUCKET is invalid"},
		{name: "invalid minio use ssl", mutate: func(e map[string]string) { e["MINIO_USE_SSL"] = "maybe" }, wantErr: "MINIO_USE_SSL must be true or false"},
		{name: "invalid access token ttl", mutate: func(e map[string]string) { e["ACCESS_TOKEN_TTL"] = "soon" }, wantErr: "ACCESS_TOKEN_TTL must be a duration"},
		{name: "non-positive refresh token ttl", mutate: func(e map[string]string) { e["REFRESH_TOKEN_TTL"] = "0s" }, wantErr: "REFRESH_TOKEN_TTL must be positive"},
		{name: "invalid engine workers", mutate: func(e map[string]string) { e["ENGINE_WORKERS"] = "0" }, wantErr: "ENGINE_WORKERS must be between 1 and 64"},
		{name: "non-numeric engine parallelism", mutate: func(e map[string]string) { e["ENGINE_RUN_PARALLELISM"] = "many" }, wantErr: "ENGINE_RUN_PARALLELISM must be an integer"},
		{name: "invalid run timeout", mutate: func(e map[string]string) { e["ENGINE_RUN_TIMEOUT_MS"] = "500" }, wantErr: "ENGINE_RUN_TIMEOUT_MS must be between"},
		{name: "invalid doc workers", mutate: func(e map[string]string) { e["DOC_WORKERS"] = "99" }, wantErr: "DOC_WORKERS must be between"},
		{name: "invalid http allow private", mutate: func(e map[string]string) { e["HTTP_NODE_ALLOW_PRIVATE"] = "yes" }, wantErr: "HTTP_NODE_ALLOW_PRIVATE must be true or false"},
		{name: "half configured wechat", mutate: func(e map[string]string) { e["WECHAT_APPID"] = "wx123" }, wantErr: "WECHAT_APPID and WECHAT_SECRET must be set together"},
		{name: "invalid login max attempts", mutate: func(e map[string]string) { e["RATE_LIMIT_LOGIN_MAX_ATTEMPTS"] = "0" }, wantErr: "RATE_LIMIT_LOGIN_MAX_ATTEMPTS must be between 1 and 100"},
		{name: "invalid login window", mutate: func(e map[string]string) { e["RATE_LIMIT_LOGIN_WINDOW"] = "-1m" }, wantErr: "RATE_LIMIT_LOGIN_WINDOW must be positive"},
		{name: "invalid max concurrent runs", mutate: func(e map[string]string) { e["RATE_LIMIT_MAX_CONCURRENT_RUNS"] = "abc" }, wantErr: "RATE_LIMIT_MAX_CONCURRENT_RUNS must be an integer"},
		{name: "invalid daily runs", mutate: func(e map[string]string) { e["RATE_LIMIT_DAILY_RUNS"] = "0" }, wantErr: "RATE_LIMIT_DAILY_RUNS must be between 1 and 1000000"},
		{name: "invalid cors origin", mutate: func(e map[string]string) { e["CORS_ALLOWED_ORIGINS"] = "not-a-url" }, wantErr: "CORS_ALLOWED_ORIGINS is invalid"},
		{name: "cors origin with path", mutate: func(e map[string]string) { e["CORS_ALLOWED_ORIGINS"] = "http://localhost:5173/app" }, wantErr: "CORS_ALLOWED_ORIGINS is invalid"},
		{name: "cors only separators", mutate: func(e map[string]string) { e["CORS_ALLOWED_ORIGINS"] = " , " }, wantErr: "CORS_ALLOWED_ORIGINS is invalid"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			env := validEnv()
			tt.mutate(env)
			_, err := LoadFrom(envFunc(env))
			if err == nil {
				t.Fatalf("LoadFrom() error = nil, want containing %q", tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("LoadFrom() error = %q, want containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestLoadFromReportsAllErrors(t *testing.T) {
	t.Parallel()
	env := validEnv()
	delete(env, "MYSQL_DSN")
	delete(env, "JWT_SECRET")
	_, err := LoadFrom(envFunc(env))
	if err == nil {
		t.Fatal("LoadFrom() error = nil, want multiple errors")
	}
	for _, want := range []string{"MYSQL_DSN is required", "JWT_SECRET is required"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not contain %q", err, want)
		}
	}
}

func TestEncKeyRawBase64Accepted(t *testing.T) {
	t.Parallel()
	env := validEnv()
	env["MODEL_CONFIG_ENC_KEY"] = strings.TrimRight(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32)), "=")
	cfg, err := LoadFrom(envFunc(env))
	if err != nil {
		t.Fatalf("LoadFrom() error = %v", err)
	}
	if len(cfg.ModelConfigEncKey) != 32 {
		t.Errorf("len(ModelConfigEncKey) = %d, want 32", len(cfg.ModelConfigEncKey))
	}
}
