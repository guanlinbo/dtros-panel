.PHONY: build test check race integration lint vuln alerts generate sdk up down migrate status coverage bench load
build:
	go build -o bin/ ./cmd/...
test:
	go test ./...
check: build test
	go vet -tags=integration ./...
	test -z "$$(gofmt -l cmd internal database tests)"
race:
	go test -race ./...
integration:
	go test -count=1 -race -tags=integration -timeout=4m ./tests
coverage:
	sh scripts/coverage.sh
bench:
	GOMAXPROCS=2 go test -run "^$$" -bench "^BenchmarkRouting$$" -benchtime=250ms -count=5 -benchmem ./internal/routing
load:
	DTROS_LOAD=1 GOMAXPROCS=2 go test -tags=integration -count=1 -timeout=2m -v -run "^TestLocalLoad$$" ./tests
lint:
	golangci-lint run --build-tags integration ./...
vuln:
	govulncheck ./...
alerts:
	promtool check rules deployments/prometheus/alerts.yml
	cd deployments/prometheus && promtool test rules alerts_test.yml
generate:
	sqlc generate
sdk:
	cd api/sdk && npm ci --ignore-scripts && npm run generate && npm run check
up:
	docker compose pull postgres valkey mailpit
	docker compose build migrate caddy
	docker compose up -d --wait --pull never api worker caddy
down:
	docker compose down
migrate:
	go run ./cmd/migrate up
status:
	go run ./cmd/migrate status
