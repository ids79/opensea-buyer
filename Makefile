DB_MIGRATE_URL = postgres://login:pass@localhost:5432/opensea?sslmode=disable
MIGRATE_PATH = ./migration/postgres

run:
	go run ./cmd/app

lint:
	golangci-lint run

up:
	docker compose up --build --force-recreate

down:
	docker compose down

.PHONY: test
test:
	go test -cover ./...
	forge test -vv

integration-test:
	go test -count=1 -v -tags=integration ./test/integration

migrate-install:
	go install -tags 'postgres' github.com/golang-migrate/migrate/v4/cmd/migrate@v4.20.1

migrate-create:
	@read -p "Name:" name; \
	migrate create -ext sql -dir "$(MIGRATE_PATH)" $$name

migrate-up:
	migrate -database "$(DB_MIGRATE_URL)" -path "$(MIGRATE_PATH)" up

migrate-down:
	migrate -database "$(DB_MIGRATE_URL)" -path "$(MIGRATE_PATH)" down -all

generate: grpc_gen
	go generate ./...

grpc_gen:
	mkdir -p ./gen/grpc/buyer_grpc_v1
	protoc \
	  --proto_path=api/grpc \
	  --go_out=./gen/grpc/buyer_grpc_v1 --go_opt=paths=source_relative \
	  --go-grpc_out=./gen/grpc/buyer_grpc_v1 --go-grpc_opt=paths=source_relative \
	  buyer.proto

mockery-install:
	go install github.com/vektra/mockery/v3@v3.8.0

oapi-install:
	go install github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@latest

install-lint-deps:
	(which golangci-lint > /dev/null) || curl -sSfL https://raw.githubusercontent.com/golangci/golangci-lint/master/install.sh | sh -s -- -b $(shell go env GOPATH)/bin v2.4.0
