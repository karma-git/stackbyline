VSCE ?= npx --yes @vscode/vsce@3.9.2

.PHONY: demo cli vsix build test check
demo:
	docker compose --env-file demo.env up --build -d
cli:
	go build -o bin/community ./cmd/community
vsix:
	mkdir -p bin/vscode
	cp LICENSE editors/vscode/.vscodeignore editors/vscode/package.json editors/vscode/README.md editors/vscode/*.js internal/articlecheck/article-frontmatter.v1.schema.json bin/vscode/
	cd bin/vscode && $(VSCE) package --no-dependencies --out ../stackbyline.vsix
build:
	npm --prefix web ci
	npm --prefix web run build
	go build -o bin/ ./cmd/...
test: cli
	STACKBYLINE_TEST_CLI="$(CURDIR)/bin/community" go test -race -p=1 ./...
	go vet ./...
	bin/community check --git --json internal/app/examples/
	STACKBYLINE_TEST_CLI="$(CURDIR)/bin/community" npm --prefix editors/vscode test
check: build test
	docker compose --env-file demo.env config -q
	helm lint deploy/helm
