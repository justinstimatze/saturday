# Saturday — workspace Makefile.
#
# Each Go module produces a binary. `make build` writes them under ./bin/
# with a git-derived version baked in via -ldflags. `make install` writes
# them to $(go env GOPATH)/bin instead. Version handling per the project's
# Go-CLI convention: `var version = "dev"` overridden by `-X main.version`.

VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -ldflags "-X main.version=$(VERSION)"
GOBIN   := $(shell go env GOPATH)/bin
BINDIR  := bin

.PHONY: all build install install-timer test vet lint tidy hooks ci version clean shell-check

all: build

build:
	@mkdir -p $(BINDIR)
	@cd saturday-mayor    && go build $(LDFLAGS) -o ../$(BINDIR)/saturday-mayor .
	@cd watcher           && go build $(LDFLAGS) -o ../$(BINDIR)/saturday-watcher .
	@cd saturday-hook     && go build $(LDFLAGS) -o ../$(BINDIR)/saturday-hook .
	@cd saturday-stage    && go build $(LDFLAGS) -o ../$(BINDIR)/saturday-stage .
	@cd saturday-thinking && go build $(LDFLAGS) -o ../$(BINDIR)/saturday-thinking .
	@cd sync              && go build $(LDFLAGS) -o ../$(BINDIR)/saturday-sync .
	@cd saturday-voice    && go build $(LDFLAGS) -o ../$(BINDIR)/saturday-voice .
	@cd transcript-rotate && go build $(LDFLAGS) -o ../$(BINDIR)/saturday-transcript-rotate .
	@cd harness           && go build $(LDFLAGS) -o ../$(BINDIR)/saturday ./cmd/saturday
	@echo "built $(VERSION) → $(BINDIR)/"

install:
	@cd saturday-mayor    && go build $(LDFLAGS) -o $(GOBIN)/saturday-mayor .
	@cd watcher           && go build $(LDFLAGS) -o $(GOBIN)/saturday-watcher .
	@cd saturday-hook     && go build $(LDFLAGS) -o $(GOBIN)/saturday-hook .
	@cd saturday-stage    && go build $(LDFLAGS) -o $(GOBIN)/saturday-stage .
	@cd saturday-thinking && go build $(LDFLAGS) -o $(GOBIN)/saturday-thinking .
	@cd sync              && go build $(LDFLAGS) -o $(GOBIN)/saturday-sync .
	@cd saturday-voice    && go build $(LDFLAGS) -o $(GOBIN)/saturday-voice .
	@cd transcript-rotate && go build $(LDFLAGS) -o $(GOBIN)/saturday-transcript-rotate .
	@cd harness           && go build $(LDFLAGS) -o $(GOBIN)/saturday ./cmd/saturday
	@echo "installed $(VERSION) → $(GOBIN)/"

# The daily transcript sweep (deploy/systemd/): installs its binary and the
# two user units, then starts the timer. Undo: systemctl --user disable --now
# saturday-transcript-rotate.timer.
UNITDIR := $(HOME)/.config/systemd/user
install-timer:
	@cd transcript-rotate && go build $(LDFLAGS) -o $(GOBIN)/saturday-transcript-rotate .
	@mkdir -p $(UNITDIR)
	@install -m 0644 deploy/systemd/saturday-transcript-rotate.service deploy/systemd/saturday-transcript-rotate.timer $(UNITDIR)/
	@systemctl --user daemon-reload
	@systemctl --user enable --now saturday-transcript-rotate.timer
	@systemctl --user list-timers saturday-transcript-rotate.timer --no-pager

# go.work has no module at the root, so ./... matches nothing; list each one.
WORKSPACE_PKGS = $$(go list -m -f '{{.Path}}/...')

test:
	@go test $(WORKSPACE_PKGS)

vet:
	@go vet $(WORKSPACE_PKGS)

# saturday-cockpit is bash, not Go, so none of the Go gates see it.
shell-check:
	@shellcheck -x -P SCRIPTDIR -S warning bin/saturday-cockpit bin/saturday-cockpit-term bin/cockpit-*.sh bin/test-cockpit-*.sh
	@bin/test-cockpit-lib.sh >/dev/null || bin/test-cockpit-lib.sh
	@bin/test-cockpit-tmux.sh >/dev/null || bin/test-cockpit-tmux.sh
	@bin/test-cockpit-detached.sh >/dev/null || bin/test-cockpit-detached.sh

lint:
	@golangci-lint run ./...

tidy:
	@for d in saturday-mayor watcher saturday-hook saturday-stage saturday-thinking sync eval eval/router llmcore inject settle watcherclient stageclient orchestrator moshiclient saturday-voice harness; do \
		(cd $$d && go mod tidy); \
	done

hooks:
	@git config core.hooksPath .githooks
	@echo "git hooks → .githooks/ (pre-commit will mirror CI on every commit)"

# `make ci` runs the exact gates the GitHub Actions workflow does, locally,
# in the same per-module loop. Use it to debug CI failures without pushing.
ci:
	@out=$$(gofmt -l .); \
	if [ -n "$$out" ]; then echo "gofmt drift in:"; echo "$$out"; exit 1; fi
	@for d in eval eval/router llmcore saturday-hook saturday-mayor saturday-stage saturday-thinking sync watcher inject settle watcherclient stageclient orchestrator moshiclient saturday-voice harness; do \
		(cd $$d && go vet ./...) || exit 1; \
	done
	@for d in eval eval/router llmcore saturday-hook saturday-mayor saturday-stage saturday-thinking sync watcher inject settle watcherclient stageclient orchestrator moshiclient saturday-voice harness; do \
		(cd $$d && go test -race ./...) || exit 1; \
	done
	@$(MAKE) shell-check
	@$(MAKE) build >/dev/null
	@echo "ci ✓"

version:
	@echo $(VERSION)

clean:
	@rm -rf $(BINDIR)
