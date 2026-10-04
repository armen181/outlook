# outlookgo — build and run tasks.

BINARY   := outlookgo
DESKTOP  := outlookgo-desktop
VERSION ?= 0.1.0
LDFLAGS  := -s -w -X main.version=$(VERSION)

.PHONY: build build-desktop run run-desktop install-desktop test race cover vet lint fmt fmt-check check install dist clean

build: ## Build the CLI/server binary (pure Go, no system deps)
	go build -trimpath -ldflags "$(LDFLAGS)" -o $(BINARY) ./cmd/outlookgo

build-desktop: ## Build the native desktop app (needs gtk3 + webkit2gtk-4.1 dev packages)
	go build -trimpath -ldflags "$(LDFLAGS)" -o $(DESKTOP) ./cmd/outlookgo-desktop

run: build ## Build and start the web app (opens http://127.0.0.1:8484)
	./$(BINARY) serve

run-desktop: build-desktop ## Build and start the native desktop app (window + tray)
	./$(DESKTOP)

install-desktop: build-desktop ## Add Outlook Go to the application menu
	./$(DESKTOP) --install

test: ## Run all tests
	go test -timeout 300s ./...

race: ## Run tests with the race detector
	go test -race -timeout 600s ./...

cover: ## Show per-package coverage
	go test -cover ./...

vet: ## Run go vet
	go vet ./...

lint: ## Run golangci-lint (install: https://golangci-lint.run)
	golangci-lint run

fmt-check: ## Fail when the tree is not gofmt-clean
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "not gofmt-clean:"; echo "$$out"; exit 1; fi

fmt: ## Format the source tree
	gofmt -w .

check: fmt-check vet test ## Run the gates: formatting, vet, tests

install: ## Install the CLI to $(go env GOPATH)/bin
	go install -trimpath -ldflags "$(LDFLAGS)" ./cmd/outlookgo

dist: build build-desktop ## Build versioned tarballs in dist/
	mkdir -p dist
	tar -czf dist/$(BINARY)-$(VERSION)-linux-amd64.tar.gz $(BINARY) scripts/install.sh README.md LICENSE
	tar -czf dist/$(DESKTOP)-$(VERSION)-linux-amd64.tar.gz $(DESKTOP) scripts/install.sh README.md LICENSE
	@echo "created:" && ls -1 dist

clean: ## Remove build artifacts
	rm -f $(BINARY) $(DESKTOP)
	rm -rf dist
