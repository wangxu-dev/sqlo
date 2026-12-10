BINARY := bin/sqlo
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: build test clean link

build:
	CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -o $(BINARY) ./cmd/sqlo

link: build
	mkdir -p $(HOME)/.local/bin
	ln -sf $(CURDIR)/$(BINARY) $(HOME)/.local/bin/sqlo

test:
	go test -v ./...

clean:
	rm -rf bin/
