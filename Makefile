BINARY  := mctl
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
COMMIT  := $(shell git rev-parse --short HEAD 2>/dev/null || echo "none")
DATE    := $(shell date -u +%Y-%m-%dT%H:%M:%SZ)

LDFLAGS := -s -w \
	-X main.version=$(VERSION) \
	-X main.commit=$(COMMIT) \
	-X main.date=$(DATE)

DIST    := dist
GOBUILD := CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)"

.PHONY: all local clean \
	linux-amd64 linux-arm64 linux-armv7 linux-386 linux-riscv64 linux-loong64

all: linux-amd64 linux-arm64 linux-armv7 linux-386 linux-riscv64 linux-loong64

linux-amd64:
	@mkdir -p $(DIST)/$@
	GOOS=linux GOARCH=amd64 $(GOBUILD) -o $(DIST)/$@/$(BINARY) .
	@echo "  -> $(DIST)/$@/$(BINARY)"

linux-arm64:
	@mkdir -p $(DIST)/$@
	GOOS=linux GOARCH=arm64 $(GOBUILD) -o $(DIST)/$@/$(BINARY) .
	@echo "  -> $(DIST)/$@/$(BINARY)"

linux-armv7:
	@mkdir -p $(DIST)/$@
	GOOS=linux GOARCH=arm GOARM=7 $(GOBUILD) -o $(DIST)/$@/$(BINARY) .
	@echo "  -> $(DIST)/$@/$(BINARY)"

linux-386:
	@mkdir -p $(DIST)/$@
	GOOS=linux GOARCH=386 $(GOBUILD) -o $(DIST)/$@/$(BINARY) .
	@echo "  -> $(DIST)/$@/$(BINARY)"

linux-riscv64:
	@mkdir -p $(DIST)/$@
	GOOS=linux GOARCH=riscv64 $(GOBUILD) -o $(DIST)/$@/$(BINARY) .
	@echo "  -> $(DIST)/$@/$(BINARY)"

linux-loong64:
	@mkdir -p $(DIST)/$@
	GOOS=linux GOARCH=loong64 $(GOBUILD) -o $(DIST)/$@/$(BINARY) .
	@echo "  -> $(DIST)/$@/$(BINARY)"

# Build for current host
local:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(BINARY) .
	@echo "  -> ./$(BINARY)  ($(shell go env GOOS)/$(shell go env GOARCH))"

clean:
	rm -rf $(DIST) $(BINARY)
