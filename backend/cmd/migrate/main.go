// Command migrate applies or rolls back the embedded SQL migrations.
//
// Usage:
//
//	go run ./cmd/migrate [up|down]   (default: up)
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	mysqlDriver "github.com/go-sql-driver/mysql"
	"github.com/golang-migrate/migrate/v4"
	migratemysql "github.com/golang-migrate/migrate/v4/database/mysql"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/joho/godotenv"

	"github.com/flowpilot/flowpilot/backend/internal/config"
	"github.com/flowpilot/flowpilot/backend/internal/platform/logger"
	"github.com/flowpilot/flowpilot/backend/migrations"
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

func run(args []string) error {
	command := "up"
	if len(args) > 0 {
		command = args[0]
	}
	if len(args) > 1 || (command != "up" && command != "down") {
		return errors.New("usage: migrate [up|down]")
	}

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

	switch command {
	case "up":
		err = migrator.Up()
	case "down":
		err = migrator.Down()
	}
	if err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("migrate %s: %w", command, err)
	}
	if errors.Is(err, migrate.ErrNoChange) {
		log.Info("no migration changes", "command", command)
	}

	version, dirty, versionErr := migrator.Version()
	if versionErr != nil && !errors.Is(versionErr, migrate.ErrNilVersion) {
		return fmt.Errorf("read migration version: %w", versionErr)
	}
	if errors.Is(versionErr, migrate.ErrNilVersion) {
		log.Info(msgFinished, "command", command, "version", "none")
		return nil
	}
	log.Info(msgFinished, "command", command, "version", version, "dirty", dirty)
	return nil
}
