# ============================================================
# NetWatch Pinger — Multi-stage Dockerfile
# Builds: Vue 3 frontend + Go backend into a single image
# ============================================================

# ---- Stage 1: Frontend build ----
FROM node:20-alpine AS frontend-build

WORKDIR /build/frontend
COPY frontend/package.json frontend/package-lock.json* ./
RUN npm install
COPY frontend/ ./
RUN npm run build

# ---- Stage 2: Backend build ----
FROM golang:1.24-alpine AS backend-build

RUN apk add --no-cache gcc musl-dev

WORKDIR /build/backend
COPY backend/go.mod backend/go.sum ./
COPY backend/vendor/ ./vendor/
COPY backend/ ./
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -mod=vendor -o /pinger ./cmd/pinger/

# ---- Stage 3: Runtime ----
FROM alpine:3.19

RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S pinger && adduser -S pinger -G pinger

WORKDIR /app

COPY --from=backend-build /pinger /app/pinger
COPY --from=frontend-build /build/frontend/dist /app/frontend/dist

RUN mkdir -p /app/reports && chown -R pinger:pinger /app

# CAP_NET_RAW lets the non-root pinger user open raw ICMP sockets
# (backend/internal/ping/icmpprobe_linux.go) — must run *after* the chown
# above, since chown strips file capabilities on Linux. This alone is
# sufficient under default container capability bounding sets; clusters that
# drop NET_RAW from the default set (e.g. Pod Security "restricted") must
# also grant it via securityContext, as k8s/backend.yaml already does — both
# together is the verified-working combination (setcap's file-permitted bit
# needs the capability in the bounding set at exec time either way).
RUN apk add --no-cache libcap \
    && setcap cap_net_raw+ep /app/pinger \
    && apk del libcap

EXPOSE 8080

USER pinger

CMD ["/app/pinger"]
