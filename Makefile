.PHONY: demo cli build test check
demo:
	docker compose --env-file demo.env up --build -d
cli:
	go build -o bin/community ./cmd/community
build:
	npm --prefix web ci
	npm --prefix web run build
	go build -o bin/ ./cmd/...
test:
	go test -race ./...
	go vet ./...
check: build test
	docker compose --env-file demo.env config -q
	helm lint deploy/helm
