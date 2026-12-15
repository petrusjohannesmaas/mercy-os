BIN := bin/mercy-registry
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
PORT ?= 5080

.DEFAULT_GOAL := build
.PHONY: build run test e2e conformance deploy

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o $(BIN) ./cmd/mercy-registry

# A local registry on localhost, with its data in ./data and the user "dev", password "dev".
run: build
	@mkdir -p data
	@test -s data/credentials || printf dev | $(BIN) hash-password dev > data/credentials
	$(BIN) serve --listen 127.0.0.1:$(PORT) --root data/store --credentials data/credentials

test:
	go vet ./...
	go test -race ./...

# Pushes and pulls real files with oras. SIZE_MB=1500 tries an ISO-sized one.
e2e: build
	BIN=$(BIN) scripts/e2e.sh

# CONFORMANCE is the path to the built OCI suite. See the README.
conformance:
	scripts/conformance.sh

# make deploy VM=root@registry.lan
deploy: build
	@test -n "$(VM)" || { echo "Say where: make deploy VM=root@registry.lan"; exit 1; }
	scp $(BIN) $(VM):/usr/local/bin/mercy-registry.new
	ssh $(VM) 'chmod 0755 /usr/local/bin/mercy-registry.new && mv /usr/local/bin/mercy-registry.new /usr/local/bin/mercy-registry && systemctl restart mercy-registry'
