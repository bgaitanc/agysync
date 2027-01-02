VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)
PREFIX ?= /usr/local
MANDIR ?= $(PREFIX)/share/man
REMOTE ?= origin
RELEASE_BRANCH ?= main

RELEASE_FLAGS := --remote "$(REMOTE)" --branch "$(RELEASE_BRANCH)"
ifeq ($(PRETEND),1)
RELEASE_FLAGS += --pretend
endif
ifeq ($(NO_PUSH),1)
RELEASE_FLAGS += --no-push
endif
ifeq ($(SKIP_CHECKS),1)
RELEASE_FLAGS += --skip-checks
endif

# Only forward VERSION to `make release` when explicitly set on the command line.
EXPLICIT_VERSION := $(if $(filter command line,$(origin VERSION)),$(VERSION),)

.PHONY: help test build install build-all install-man uninstall-man clean \
        ui-check ui-build \
        release release-patch release-minor release-major

help:
	@echo "Build & test targets:"
	@echo "  make test                         Run Go unit/integration tests with -race"
	@echo "  make build                        Build local binary into bin/agysync"
	@echo "  make install                      Install agysync into GOBIN/GOPATH"
	@echo "  make build-all                    Cross-compile linux/windows/darwin binaries into dist/"
	@echo "  make install-man [PREFIX=...]     Install EN and ES man pages"
	@echo "  make uninstall-man [PREFIX=...]   Remove installed man pages"
	@echo "  make ui-check                     Run Vue 3 TypeScript check (web/)"
	@echo "  make ui-build                     Build embedded web UI into internal/webui/dist/"
	@echo "  make clean                        Remove bin/ and dist/"
	@echo ""
	@echo "Release targets:"
	@echo "  make release-patch                Bump patch version (vX.Y.Z -> vX.Y.(Z+1)), tag & push"
	@echo "  make release-minor                Bump minor version (vX.Y.Z -> vX.(Y+1).0), tag & push"
	@echo "  make release-major                Bump major version (vX.Y.Z -> v(X+1).0.0), tag & push"
	@echo "  make release VERSION=vX.Y.Z       Create & push an explicit SemVer tag (supports pre-releases)"
	@echo ""
	@echo "Release options (combine with any release target):"
	@echo "  PRETEND=1                         Run checks and show summary/commands without tagging or pushing"
	@echo "  NO_PUSH=1                         Create the annotated local tag only (skip git push)"
	@echo "  SKIP_CHECKS=1                     Skip local go test and multi-OS go vet checks"
	@echo "  REMOTE=<name>                     Target git remote (default: origin)"
	@echo "  RELEASE_BRANCH=<name>             Required branch (default: main)"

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

ui-check:
	cd web && npm run check

ui-build:
	cd web && npm ci && npm run build

release-patch:
	@./scripts/release.sh patch $(RELEASE_FLAGS)

release-minor:
	@./scripts/release.sh minor $(RELEASE_FLAGS)

release-major:
	@./scripts/release.sh major $(RELEASE_FLAGS)

release:
	@./scripts/release.sh $(if $(EXPLICIT_VERSION),--version "$(EXPLICIT_VERSION)",) $(RELEASE_FLAGS)
