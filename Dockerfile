# syntax=docker/dockerfile:1@sha256:572cebbc2b15e6f84c077742952674889cb63cd5e9b80abdffcbe587b6f19183

FROM golang:1.27.5-alpine3.24@sha256:73ccbb50bd7aee45389a12248d61e76f144a841429551fd6208201b535b09868 AS builder
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/dined ./cmd/dined \
    && CGO_ENABLED=0 GOOS=linux go build -o /out/photo-storage ./cmd/photo-storage

FROM alpine:3.25.1@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e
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
