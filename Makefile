.PHONY: build web test lint db

# Produces bin/simplepanel with the web interface embedded.
# Release from a clean checkout: assets of earlier builds stay in dist otherwise.
build: web
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o bin/simplepanel ./cmd/simplepanel

web:
	cd web && npm ci && npm run build
	cp -R web/out/. internal/webui/dist/

# Needs TEST_DATABASE_URL; see CONTRIBUTING.md.
test:
	go test -race ./...
	cd web && npm test

lint:
	test -z "$$(gofmt -l cmd internal)"
	go vet ./...
	cd web && npm run lint && npm run typecheck

# PostgreSQL for development, on port 5432.
db:
	docker compose up -d --wait
