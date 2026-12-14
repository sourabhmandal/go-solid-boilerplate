# Multi-stage Dockerfile for Go Backend Template

# Stage 1: Build binary
FROM golang:1.26-alpine AS builder

ARG VERSION=0.1.0

WORKDIR /app

RUN apk add --no-cache git

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-w -s -X 'sambhav-support-chat/internal/config.Version=${VERSION}'" -o app cmd/main.go

# Stage 2: Minimal runtime image
FROM alpine:3.20

ARG VERSION=0.1.0
ENV APP_VERSION=${VERSION}

WORKDIR /app

RUN apk --no-cache add ca-certificates tzdata

COPY --from=builder /app/app .
COPY --from=builder /app/pkg/schema ./pkg/schema

EXPOSE 8000

ENTRYPOINT ["./app"]
