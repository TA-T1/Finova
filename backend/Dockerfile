# Finova backend image: API + data tools + migrations + demo data
# Build from repo root:  docker build -f backend/Dockerfile -t finova-backend backend
FROM golang:1.27 AS build
ENV GOPROXY=https://goproxy.cn,https://goproxy.io,direct
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/api ./cmd/api \
 && CGO_ENABLED=0 go build -o /out/backfill ./cmd/backfill \
 && CGO_ENABLED=0 go build -o /out/metrics ./cmd/metrics

FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends postgresql-client ca-certificates tzdata \
 && rm -rf /var/lib/apt/lists/*
WORKDIR /app
COPY --from=build /out/ /app/bin/
COPY migrations /app/migrations
COPY testdata /app/testdata
COPY docker-entrypoint-init.sh /app/init.sh
RUN chmod +x /app/init.sh
ENV APP_PORT=8080
EXPOSE 8080
CMD ["/app/bin/api"]
