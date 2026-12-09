VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)
PREFIX ?= /usr/local
MANDIR ?= $(PREFIX)/share/man

.PHONY: test build install build-all install-man uninstall-man clean

test:
	go test -v -race ./...

build:
	@mkdir -p bin
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o bin/agysync ./cmd/agysync

install:
	CGO_ENABLED=0 go install -ldflags "$(LDFLAGS)" ./cmd/agysync

build-all:
	@mkdir -p dist
	CGO_ENABLED=0 GOOS=linux   GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o dist/agysync-linux-amd64 ./cmd/agysync
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o dist/agysync-windows-amd64.exe ./cmd/agysync
	CGO_ENABLED=0 GOOS=darwin  GOARCH=arm64 go build -ldflags "$(LDFLAGS)" -o dist/agysync-darwin-arm64 ./cmd/agysync
	CGO_ENABLED=0 GOOS=darwin  GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o dist/agysync-darwin-amd64 ./cmd/agysync

install-man:
	install -d "$(DESTDIR)$(MANDIR)/man1" "$(DESTDIR)$(MANDIR)/es/man1"
	install -m 644 docs/man/man1/agysync.1 "$(DESTDIR)$(MANDIR)/man1/agysync.1"
	install -m 644 docs/man/es/man1/agysync.1 "$(DESTDIR)$(MANDIR)/es/man1/agysync.1"

uninstall-man:
	rm -f "$(DESTDIR)$(MANDIR)/man1/agysync.1" "$(DESTDIR)$(MANDIR)/es/man1/agysync.1"

clean:
	rm -rf bin dist
