// Command migrate applies or rolls back the embedded SQL migrations.
//
// Usage:
//
//	go run ./cmd/migrate [up]                 (default: up; applies all pending migrations)
//	go run ./cmd/migrate down [steps]         (rolls back the latest 1 migration by default; steps must be a positive integer)
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"time"

	mysqlDriver "github.com/go-sql-driver/mysql"
	"github.com/golang-migrate/migrate/v4"
	migratemysql "github.com/golang-migrate/migrate/v4/database/mysql"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/joho/godotenv"

	"github.com/zhian9/FlowPilot/backend/internal/config"
	"github.com/zhian9/FlowPilot/backend/internal/platform/logger"
	"github.com/zhian9/FlowPilot/backend/migrations"
)

const (
	pingTimeout = 15 * time.Second
	msgFinished = "migration finished"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		bootstrap := slog.New(slog.NewJSONHandler(os.Stderr, nil))
		bootstrap.Error("migrate exited with error", "err", err)
		os.Exit(1)
	}
}

type migrateArgs struct {
	command string
	steps   int
}

const migrateUsage = "usage: migrate up | migrate down [steps]（steps 为正整数，默认 1）"

// parseMigrateArgs parses CLI arguments without touching the database.
// up takes no extra arguments (full up); down defaults to 1 step and accepts
// a positive integer step count.
func parseMigrateArgs(args []string) (migrateArgs, error) {
	if len(args) == 0 {
		return migrateArgs{command: "up"}, nil
	}
	switch args[0] {
	case "up":
		if len(args) != 1 {
			return migrateArgs{}, fmt.Errorf("%s: up 不接受额外参数", migrateUsage)
		}
		return migrateArgs{command: "up"}, nil
	case "down":
		steps, err := parseDownSteps(args[1:])
		if err != nil {
			return migrateArgs{}, err
		}
		return migrateArgs{command: "down", steps: steps}, nil
	default:
		return migrateArgs{}, fmt.Errorf("%s: 未知命令 %q", migrateUsage, args[0])
	}
}

// parseDownSteps returns the number of migrations to roll back (default 1)
// and rejects zero, negative, non-numeric, or extra arguments.
func parseDownSteps(args []string) (int, error) {
	if len(args) == 0 {
		return 1, nil
	}
	if len(args) > 1 {
		return 0, fmt.Errorf("%s: down 只接受一个 steps 参数", migrateUsage)
	}
	raw := args[0]
	if !isPositiveIntegerLiteral(raw) {
		return 0, fmt.Errorf("%s: steps 必须为正整数，收到 %q", migrateUsage, raw)
	}
	steps, err := strconv.Atoi(raw)
	if err != nil || steps <= 0 {
		return 0, fmt.Errorf("%s: steps 必须为正整数，收到 %q", migrateUsage, raw)
	}
	return steps, nil
}

func isPositiveIntegerLiteral(raw string) bool {
	if raw == "" {
		return false
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] < '0' || raw[i] > '9' {
			return false
		}
	}
	return true
}

func isShortLimit(err error) bool {
	var short migrate.ErrShortLimit
	return errors.As(err, &short)
}

func run(args []string) error {
	parsed, err := parseMigrateArgs(args)
	if err != nil {
		return err
	}
	command := parsed.command

	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("load .env: %w", err)
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	log := logger.New(cfg.AppEnv)
	slog.SetDefault(log)

	// Migrations may contain multiple statements per file.
	dsnCfg, err := mysqlDriver.ParseDSN(cfg.MySQLDSN)
	if err != nil {
		return fmt.Errorf("parse mysql dsn: %w", err)
	}
	dsnCfg.MultiStatements = true

	db, err := sql.Open("mysql", dsnCfg.FormatDSN())
	if err != nil {
		return fmt.Errorf("open mysql: %w", err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			log.Warn("close mysql", "err", err)
		}
	}()

	pingCtx, cancelPing := context.WithTimeout(context.Background(), pingTimeout)
	defer cancelPing()
	if err := db.PingContext(pingCtx); err != nil {
		return fmt.Errorf("ping mysql: %w", err)
	}

	source, err := iofs.New(migrations.FS, ".")
	if err != nil {
		return fmt.Errorf("load embedded migrations: %w", err)
	}
	driver, err := migratemysql.WithInstance(db, &migratemysql.Config{
		DatabaseName: dsnCfg.DBName,
	})
	if err != nil {
		return fmt.Errorf("init migrate driver: %w", err)
	}
	migrator, err := migrate.NewWithInstance("iofs", source, "mysql", driver)
	if err != nil {
		return fmt.Errorf("init migrator: %w", err)
	}
	defer func() {
		if srcErr, dbErr := migrator.Close(); srcErr != nil || dbErr != nil {
			log.Warn("close migrator", "sourceErr", srcErr, "databaseErr", dbErr)
		}
	}()

	if command == "down" {
		if _, _, versionErr := migrator.Version(); errors.Is(versionErr, migrate.ErrNilVersion) {
			log.Info("no migrations to roll back", "command", command, "steps", parsed.steps)
			log.Info(msgFinished, "command", command, "steps", parsed.steps, "version", "none")
			return nil
		} else if versionErr != nil {
			return fmt.Errorf("read migration version: %w", versionErr)
		}
	}

	switch command {
	case "up":
		err = migrator.Up()
	case "down":
		err = migrator.Steps(-parsed.steps)
	}
	switch {
	case err == nil:
	case errors.Is(err, migrate.ErrNoChange):
		log.Info("no migration changes", "command", command)
	case command == "down" && isShortLimit(err):
		log.Info("no more migrations to roll back", "command", command, "steps", parsed.steps)
	case errors.Is(err, migrate.ErrNilVersion):
		log.Info("no migrations to roll back", "command", command)
	default:
		return fmt.Errorf("migrate %s: %w", command, err)
	}

	version, dirty, versionErr := migrator.Version()
	if versionErr != nil && !errors.Is(versionErr, migrate.ErrNilVersion) {
		return fmt.Errorf("read migration version: %w", versionErr)
	}
	if errors.Is(versionErr, migrate.ErrNilVersion) {
		if command == "down" {
			log.Info(msgFinished, "command", command, "steps", parsed.steps, "version", "none")
		} else {
			log.Info(msgFinished, "command", command, "version", "none")
		}
		return nil
	}
	if command == "down" {
		log.Info(msgFinished, "command", command, "steps", parsed.steps, "version", version, "dirty", dirty)
	} else {
		log.Info(msgFinished, "command", command, "version", version, "dirty", dirty)
	}
	return nil
}
