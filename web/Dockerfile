# FlowPilot Web 生产镜像（多阶段构建）
#
# 构建（在仓库根目录执行，构建上下文为 web/）：
#   docker build -f web/Dockerfile -t flowpilot-web ./web
#
# 可选构建参数：
#   --build-arg VITE_API_BASE_URL=/api/v1   后端 API 基地址；默认空 → 同源 /api/v1（由 Nginx 反代到 backend:8080）
#   --build-arg VITE_USE_MOCK=false         生产镜像必须为 false（关闭 MSW Mock，走真实后端）
#
# 运行阶段使用 Nginx 托管静态资源，并反代 /api/ → http://backend:8080（见 web/nginx.conf）。

# ---------- 构建阶段 ----------
FROM node:22-alpine AS build

WORKDIR /app

# 与开发环境一致的 pnpm 版本（仓库 lockfile 由 pnpm 11 生成；pnpm-workspace.yaml 中的 allowBuilds 也需要 pnpm 10+）
RUN npm install -g pnpm@11.10.0

# 先复制依赖清单与 pnpm 配置（pnpm-workspace.yaml 含 allowBuilds: msw），充分利用镜像层缓存
COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
RUN pnpm install --frozen-lockfile

# 复制构建所需源码与配置（e2e/测试/文档不进入镜像构建上下文，见 .dockerignore）
COPY index.html vite.config.ts tsconfig.json tailwind.config.ts postcss.config.js ./
COPY public ./public
COPY src ./src

# 编译期环境变量：Vite 在 build 时注入 import.meta.env
ARG VITE_API_BASE_URL=""
ARG VITE_USE_MOCK=false
ENV VITE_API_BASE_URL=${VITE_API_BASE_URL} \
    VITE_USE_MOCK=${VITE_USE_MOCK}

RUN pnpm build

# ---------- 运行阶段 ----------
FROM nginx:1.27-alpine AS runtime

# 静态资源（构建产物）
COPY --from=build /app/dist /usr/share/nginx/html

# 站点配置：仅包含 server 块，覆盖镜像默认的 /etc/nginx/conf.d/default.conf
COPY nginx.conf /etc/nginx/conf.d/default.conf

EXPOSE 80

# 镜像自带的 busybox wget 做存活检查（/ 返回 SPA index.html）
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
  CMD wget -q -O /dev/null http://127.0.0.1/ || exit 1
