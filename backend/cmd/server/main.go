// Command server runs the FlowPilot HTTP backend.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"

	"github.com/zhian9/FlowPilot/backend/internal/config"
	"github.com/zhian9/FlowPilot/backend/internal/engine"
	"github.com/zhian9/FlowPilot/backend/internal/engine/nodes"
	"github.com/zhian9/FlowPilot/backend/internal/module/execution"
	"github.com/zhian9/FlowPilot/backend/internal/module/knowledge"
	"github.com/zhian9/FlowPilot/backend/internal/module/modelconfig"
	"github.com/zhian9/FlowPilot/backend/internal/module/user"
	"github.com/zhian9/FlowPilot/backend/internal/module/workflow"
	"github.com/zhian9/FlowPilot/backend/internal/platform/aiclient"
	"github.com/zhian9/FlowPilot/backend/internal/platform/crypto"
	"github.com/zhian9/FlowPilot/backend/internal/platform/logger"
	"github.com/zhian9/FlowPilot/backend/internal/platform/minio"
	"github.com/zhian9/FlowPilot/backend/internal/platform/mysql"
	"github.com/zhian9/FlowPilot/backend/internal/platform/qdrant"
	"github.com/zhian9/FlowPilot/backend/internal/platform/redis"
	"github.com/zhian9/FlowPilot/backend/internal/server"
	"github.com/zhian9/FlowPilot/backend/internal/worker"
)

const (
	startupTimeout        = 15 * time.Second
	shutdownTimeout       = 5 * time.Second
	workerShutdownTimeout = 30 * time.Second
)

func main() {
	if err := run(); err != nil {
		bootstrap := slog.New(slog.NewJSONHandler(os.Stderr, nil))
		bootstrap.Error("server exited with error", "err", err)
		os.Exit(1)
	}
}

func run() error {
	if err := loadDotEnv(); err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	log := logger.New(cfg.AppEnv)
	slog.SetDefault(log)

	startupCtx, cancelStartup := context.WithTimeout(context.Background(), startupTimeout)
	defer cancelStartup()

	db, err := mysql.Open(startupCtx, cfg.MySQLDSN, log)
	if err != nil {
		return err
	}
	defer func() {
		if err := mysql.Close(db); err != nil {
			log.Warn("close mysql", "err", err)
		}
	}()

	rdb, err := redis.New(startupCtx, cfg.Redis.Addr, cfg.Redis.Password, cfg.Redis.DB)
	if err != nil {
		return err
	}
	defer func() {
		if err := rdb.Close(); err != nil {
			log.Warn("close redis", "err", err)
		}
	}()

	qdrantClient := qdrant.New(cfg.Qdrant.URL, cfg.Qdrant.APIKey)
	if err := qdrantClient.HealthCheck(startupCtx); err != nil {
		return err
	}

	minioClient, err := minio.New(
		cfg.Minio.Endpoint,
		cfg.Minio.AccessKey,
		cfg.Minio.SecretKey,
		cfg.Minio.UseSSL,
		cfg.Minio.Bucket,
		log,
	)
	if err != nil {
		return err
	}
	if err := minioClient.EnsureBucket(startupCtx); err != nil {
		return err
	}

	cipher, err := crypto.New(cfg.ModelConfigEncKey)
	if err != nil {
		return fmt.Errorf("init model config cipher: %w", err)
	}

	userRepo := user.NewRepo(db)
	tokens := user.NewTokenManager(cfg.JWTSecret, cfg.AccessTokenTTL, cfg.RefreshTokenTTL, rdb)
	loginLimiter := user.NewLoginLimiter(rdb, cfg.RateLimit.LoginMaxAttempts, cfg.RateLimit.LoginWindow)
	userSvc := user.NewService(userRepo, tokens, loginLimiter)
	userHandler := user.NewHandler(userSvc)

	aiClient := aiclient.New(nil)
	modelConfigRepo := modelconfig.NewRepo(db)
	modelConfigSvc := modelconfig.NewService(modelConfigRepo, cipher, aiClient, aiClient)
	modelConfigHandler := modelconfig.NewHandler(modelConfigSvc)

	knowledgeRepo := knowledge.NewRepo(db)
	docQueue := knowledge.NewRedisDocQueue(rdb, log)
	knowledgeSvc := knowledge.NewService(knowledgeRepo, modelConfigSvc, qdrantClient, minioClient, docQueue, aiClient)
	modelConfigSvc.SetEmbeddingModelReferenceChecker(knowledgeSvc)
	knowledgeHandler := knowledge.NewHandler(knowledgeSvc)

	workflowRepo := workflow.NewRepo(db)
	workflowSvc := workflow.NewService(workflowRepo, modelConfigSvc, knowledgeSvc, userSvc)
	workflowHandler := workflow.NewHandler(workflowSvc)

	executionRepo := execution.NewRepo(db)
	approvalCoordinator := execution.NewApprovalCoordinator(executionRepo, 200*time.Millisecond)

	registry := engine.NewRegistry()
	registry.MustRegister(nodes.NewStart())
	registry.MustRegister(nodes.NewEnd())
	registry.MustRegister(nodes.NewCondition())
	registry.MustRegister(nodes.NewHTTP(cfg.HTTPNodeAllowPrivate))
	registry.MustRegister(nodes.NewLLM(aiClient, modelConfigSvc))
	registry.MustRegister(nodes.NewKnowledge(knowledgeSvc, modelConfigSvc, aiClient, qdrantClient))
	registry.MustRegister(nodes.NewAgent(aiClient, modelConfigSvc, knowledgeSvc, modelConfigSvc, aiClient, qdrantClient, cfg.HTTPNodeAllowPrivate))
	registry.MustRegister(nodes.NewJSONParse())
	registry.MustRegister(nodes.NewHumanApproval(approvalCoordinator))
	registry.MustRegister(nodes.NewCode())

	eventBus := execution.NewEventBus(rdb, log)
	queue := execution.NewRedisQueue(rdb, log)
	executionSvc := execution.NewService(executionRepo, workflowSvc, queue, execution.Limits{
		MaxConcurrentRuns: cfg.RateLimit.MaxConcurrentRuns,
		DailyRuns:         cfg.RateLimit.DailyRuns,
	})
	executionHandler := execution.NewHandler(executionSvc, rdb)

	runWorker := worker.New(worker.Config{
		Workers:        cfg.Engine.Workers,
		RunParallelism: cfg.Engine.RunParallelism,
		RunTimeout:     cfg.Engine.RunTimeout,
	}, executionRepo, workflowSvc, rdb, registry, eventBus, log)
	docWorker := worker.NewDocWorker(worker.DocConfig{
		Workers: cfg.DocWorkers,
	}, knowledgeRepo, minioClient, qdrantClient, aiClient, modelConfigSvc, rdb, log)

	router := server.NewRouter(server.Deps{
		Logger:             log,
		CORSAllowedOrigins: cfg.CORSAllowedOrigins,
		ReadyChecks: []server.ReadyCheck{
			{Name: "mysql", Check: func(ctx context.Context) error { return mysql.Ping(ctx, db) }},
			{Name: "redis", Check: func(ctx context.Context) error { return redis.Ping(ctx, rdb) }},
			{Name: "qdrant", Check: qdrantClient.HealthCheck},
			{Name: "minio", Check: minioClient.HealthCheck},
		},
		RegisterAPIRoutes: func(api *gin.RouterGroup) {
			userHandler.RegisterRoutes(api)
			modelConfigHandler.RegisterRoutes(api, userHandler.AuthMiddleware())
			workflowHandler.RegisterRoutes(api, userHandler.AuthMiddleware())
			executionHandler.RegisterRoutes(api, userHandler.AuthMiddleware())
			knowledgeHandler.RegisterRoutes(api, userHandler.AuthMiddleware())
		},
	})

	workerCtx, workerCancel := context.WithCancel(context.Background())
	defer workerCancel()
	if err := runWorker.Start(workerCtx); err != nil {
		return fmt.Errorf("start run worker: %w", err)
	}
	defer func() {
		stopWorkerCtx, cancel := context.WithTimeout(context.Background(), workerShutdownTimeout)
		defer cancel()
		if err := runWorker.Stop(stopWorkerCtx); err != nil {
			log.Warn("run worker shutdown", "err", err)
		}
	}()
	if err := docWorker.Start(workerCtx); err != nil {
		return fmt.Errorf("start doc worker: %w", err)
	}
	defer func() {
		stopWorkerCtx, cancel := context.WithTimeout(context.Background(), workerShutdownTimeout)
		defer cancel()
		if err := docWorker.Stop(stopWorkerCtx); err != nil {
			log.Warn("doc worker shutdown", "err", err)
		}
	}()

	httpServer := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
		// No WriteTimeout: SSE streams stay open for the lifetime of a run.
		IdleTimeout: 120 * time.Second,
	}

	serveErr := make(chan error, 1)
	go func() {
		log.Info("http server listening", "addr", cfg.HTTPAddr, "env", cfg.AppEnv)
		serveErr <- httpServer.ListenAndServe()
	}()

	stopCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	select {
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("http server: %w", err)
		}
		return nil
	case <-stopCtx.Done():
		log.Info("shutdown signal received")
	}

	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancelShutdown()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		log.Warn("graceful shutdown incomplete, forcing close", "err", err)
		if closeErr := httpServer.Close(); closeErr != nil {
			return fmt.Errorf("close http server: %w", closeErr)
		}
	}
	if err := <-serveErr; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("http server: %w", err)
	}
	log.Info("shutdown complete")
	return nil
}

// loadDotEnv loads backend/.env when present. Existing environment variables
// always take precedence. Production deployments inject variables directly.
func loadDotEnv() error {
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("load .env: %w", err)
	}
	return nil
}
