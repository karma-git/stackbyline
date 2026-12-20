VSCE ?= npx --yes @vscode/vsce@3.9.2

.PHONY: demo cli vsix build test check
demo:
	docker compose --env-file demo.env up --build -d
cli:
	go build -o bin/community ./cmd/community
vsix:
	mkdir -p bin/vscode
	cp LICENSE editors/vscode/.vscodeignore editors/vscode/package.json editors/vscode/README.md editors/vscode/client.js editors/vscode/extension.js bin/vscode/
	cd bin/vscode && $(VSCE) package --no-dependencies --out ../stackbyline.vsix
build:
	npm --prefix web ci
	npm --prefix web run build
	go build -o bin/ ./cmd/...
test:
	go test -race ./...
	go vet ./...
	npm --prefix editors/vscode test
check: build test
	docker compose --env-file demo.env config -q
	helm lint deploy/helm
