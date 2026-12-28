# Makefile for Go Backend Template

APP_NAME := app
MAIN_PKG := ./cmd/main.go

.PHONY: all build run test vet sqlc migrate-local migrate-dev migrate-prod sync-service-accounts docker-run docker-down watch clean cfn-render

all: build

build:
	@echo "Building binary..."
	@go build -o bin/$(APP_NAME) $(MAIN_PKG)

run:
	@echo "Starting server (local)..."
	@go run $(MAIN_PKG) -env=local

test:
	@echo "Running unit tests..."
	@go test -race -v ./...

vet:
	@echo "Running go vet..."
	@go vet ./...

sqlc:
	@echo "Generating sqlc repository queries..."
	@sqlc generate

migrate-local:
	@echo "Running database migrations for local..."
	@go run $(MAIN_PKG) -migrate -env=local

migrate-dev:
	@echo "Running database migrations for dev..."
	@go run $(MAIN_PKG) -migrate -env=dev

migrate-prod:
	@echo "Running database migrations for prod..."
	@go run $(MAIN_PKG) -migrate -env=prod

sync-service-accounts:
	@echo "Syncing Keycloak realm service accounts..."
	@go run $(MAIN_PKG) -service-accounts -env=local

docker-run:
	@echo "Starting docker services..."
	@docker compose up --build -d

docker-down:
	@echo "Stopping docker services..."
	@docker compose down

watch:
	@if command -v air > /dev/null; then \
		air; \
	else \
		echo "Installing air for live reload..."; \
		go install github.com/air-verse/air@latest; \
		air; \
	fi

clean:
	@echo "Cleaning up..."
	@rm -rf bin tmp main build-errors.log

cfn-render:
	@if [ -z "$(ARN)" ] || [ -z "$(OUT)" ]; then \
		echo "Error: ARN and OUT are required. Usage: make cfn-render ARN=<arn> OUT=<file>" >&2; \
		exit 1; \
	fi
	@sed "s#__KUMOLENS_SCANNER_PRINCIPAL_ARN__#$(ARN)#g" deploy/cloudformation/kumolens-readonly-role.yaml > "$(OUT)"
