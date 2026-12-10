# syntax=docker/dockerfile:1@sha256:572cebbc2b15e6f84c077742952674889cb63cd5e9b80abdffcbe587b6f19183

FROM golang:1.27.5-alpine3.24@sha256:b06f2e2c1335c73a9a528db388690cf5190e2d93d1352bfe962ddd2cfc21b968 AS builder
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/dined ./cmd/dined \
    && CGO_ENABLED=0 GOOS=linux go build -o /out/photo-storage ./cmd/photo-storage

FROM alpine:3.25.0@sha256:69447917796609cfd4bc55d0e4989e311549510ca3c5ee4eb768e25dce5f78bc
WORKDIR /app

RUN apk add --no-cache ca-certificates wget

COPY --from=builder /out/dined ./dined
COPY --from=builder /out/photo-storage ./photo-storage
COPY --from=builder /src/static ./static

RUN addgroup -S dined \
    && adduser -S -G dined dined \
    && chown -R dined:dined /app

ENV PORT=4600
ENV LOG_LEVEL=info
USER dined

EXPOSE 4600
# Startup applies migrations before listening (up to ~75s), so allow a 90s grace period.
HEALTHCHECK --interval=30s --timeout=5s --start-period=90s --retries=3 \
    CMD wget -q -O - "http://127.0.0.1:${PORT:-4600}/health" || exit 1
CMD ["./dined"]
