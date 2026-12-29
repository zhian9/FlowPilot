# FlowPilot 顶层 Makefile（中间件与常用开发命令）
# 约定：后端命令在 backend/ 下执行；前端命令在 web/ 下执行。

COMPOSE := docker compose -f deploy/docker-compose.yml --env-file deploy/.env

.PHONY: help up down ps logs up-app down-app migrate run-backend web-dev web-build test test-race lint

help:
	@echo "make up           启动中间件（MySQL/Redis/Qdrant/MinIO）"
	@echo "make down         停止中间件"
	@echo "make ps           查看容器状态与健康检查"
	@echo "make logs         跟踪容器日志"
	@echo "make up-app       构建并启动 backend + web 容器（连同中间件，需先配置 deploy/.env）"
	@echo "make down-app     停止应用容器"
	@echo "make migrate      执行数据库迁移（backend: go run ./cmd/migrate up）"
	@echo "make run-backend  启动后端（backend: go run ./cmd/server）"
	@echo "make web-dev      启动 Web 开发服务器"
	@echo "make web-build    构建 Web"
	@echo "make test         后端单元测试"
	@echo "make test-race    后端竞态检测测试"
	@echo "make lint         后端 go vet"

up:
	$(COMPOSE) up -d

down:
	$(COMPOSE) down

ps:
	$(COMPOSE) ps

logs:
	$(COMPOSE) logs -f --tail=100

up-app:
	$(COMPOSE) --profile app up -d --build

down-app:
	$(COMPOSE) --profile app down

migrate:
	cd backend && go run ./cmd/migrate up

run-backend:
	cd backend && go run ./cmd/server

web-dev:
	cd web && pnpm dev

web-build:
	cd web && pnpm build

test:
	cd backend && go test ./...

test-race:
	cd backend && go test -race ./...

lint:
	cd backend && go vet ./...
