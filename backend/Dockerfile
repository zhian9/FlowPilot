# syntax=docker/dockerfile:1

# ---- build stage -----------------------------------------------------------
# go.mod requires go >= 1.24.1 (ledongthuc/pdf); official golang:1.24-alpine
# tracks the latest 1.24.x patch. GOTOOLCHAIN=local prevents Go from trying to
# download a toolchain at build time and makes an older base image fail fast.
FROM golang:1.24-alpine AS build

WORKDIR /src

ENV CGO_ENABLED=0 \
    GOTOOLCHAIN=local

# Cache module downloads separately from source changes.
COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server \
 && go build -trimpath -ldflags="-s -w" -o /out/migrate ./cmd/migrate

# ---- runtime stage ---------------------------------------------------------
# alpine 3.20 provides /bin/sh (compose overrides entrypoint/command to run
# migrate before exec'ing the server) and busybox wget for the healthcheck.
FROM alpine:3.20 AS runtime

RUN apk add --no-cache ca-certificates tzdata \
 && addgroup -S -g 10001 flowpilot \
 && adduser -S -D -H -u 10001 -G flowpilot -h /app -s /sbin/nologin flowpilot

WORKDIR /app

# Binaries only: configuration is supplied entirely through environment
# variables at runtime (no .env or configs/ baked into the image). Migrations
# are embedded in /app/migrate via go:embed.
COPY --from=build /out/server /app/server
COPY --from=build /out/migrate /app/migrate

USER flowpilot:flowpilot

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
    CMD wget -q -O /dev/null http://127.0.0.1:8080/healthz || exit 1

ENTRYPOINT ["/app/server"]
