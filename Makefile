.PHONY: demo build test check
demo:
	docker compose --env-file demo.env up --build -d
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
