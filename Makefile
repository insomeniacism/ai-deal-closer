.PHONY: check lint vet test race eval-rules web-build types

check: lint vet test race eval-rules web-build

lint:
	@out="$$(gofmt -l cmd internal web/embed.go web/embed_test.go)"; test -z "$$out" || { echo "belum diformat: $$out"; exit 1; }

vet:
	go vet ./...

test:
	go test ./...

# Paket dengan transaksi stok, kunci, dan goroutine.
race:
	go test -race ./internal/agent ./internal/app ./internal/llm ./internal/modules/...

eval-rules:
	go run ./cmd/eval -rules

web-build:
	cd web && npm ci && npm test && npm run build

types:
	cd web && npm run types
