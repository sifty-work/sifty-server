BINARY   := bin/sifty
VERSION  := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS  := -X main.version=$(VERSION)
GO_BUILD := go build -ldflags "$(LDFLAGS)"

.PHONY: build dev check budget clean web release rollback deploy uncomment

web:
	@set -euo pipefail; \
	version=$$(grep '^version=' web/release.txt | cut -d= -f2); \
	url=$$(grep '^url=' web/release.txt | cut -d= -f2); \
	want=$$(grep '^sha256=' web/release.txt | cut -d= -f2); \
	marker="web/dist/.version"; \
	if [ -f "$$marker" ] && [ "$$(cat $$marker)" = "$$want" ]; then \
	  echo "web/dist already holds web client $$version"; \
	  exit 0; \
	fi; \
	echo "Downloading web client $$version from $$url"; \
	archive=$$(mktemp "$${TMPDIR:-/tmp}/sifty-web.XXXXXX"); \
	trap 'rm -f "$$archive"' EXIT; \
	curl -fsSL "$$url" -o "$$archive"; \
	got=$$(shasum -a 256 "$$archive" | awk '{print $$1}'); \
	if [ "$$got" != "$$want" ]; then \
	  echo "SHA-256 mismatch: got $$got, want $$want" >&2; \
	  exit 1; \
	fi; \
	rm -rf web/dist; \
	mkdir -p web/dist; touch web/dist/.gitkeep; \
	tar -xzf "$$archive" -C web/dist --strip-components=0; \
	echo "$$want" > "$$marker"; \
	echo "Unpacked web client $$version into web/dist"

build: web
	mkdir -p bin
	$(GO_BUILD) -o $(BINARY) ./cmd/sifty

dev:
	@echo "Starting server on http://127.0.0.1:7300"
	@echo "To run the web client: npm run dev  (in a sifty-web checkout)"
	$(BINARY) migrate --data-dir .dev/data
	$(BINARY) serve --offline $$([ -n "$${SIFTY_REPLAY_DIR:-}" ] && echo "--replay $$SIFTY_REPLAY_DIR") --data-dir .dev/data --port 7300

dev-reset:
	rm -rf .dev/data

uncomment:
	@go run ./cmd/uncomment -w $$(git ls-files --cached '*.go' | grep -v 'testdata/' | grep -v 'web/dist')

release: web
	@set -euo pipefail; \
	api_sha=$$(shasum -a 256 api/openapi.yaml | awk '{print $$1}'); \
	if [ ! -f web/dist/api.sha256 ]; then \
	  echo "web/dist/api.sha256 not found; run make web first" >&2; \
	  exit 1; \
	fi; \
	pinned=$$(cat web/dist/api.sha256); \
	if [ "$$pinned" != "$$api_sha" ]; then \
	  echo "Release refused: web/dist/api.sha256 ($$pinned) does not match" >&2; \
	  echo "api/openapi.yaml SHA-256 ($$api_sha)." >&2; \
	  echo "Publish a new web client built against the current API description." >&2; \
	  exit 1; \
	fi
	@bash scripts/release.sh

deploy:
	@bash scripts/deploy.sh

rollback:
	@CONFIRM=$(CONFIRM) bash scripts/rollback.sh

check: build
	@echo "--- gofmt ---"
	@gofmt_out=$$(gofmt -l cmd internal api web extension); \
	 if [ -n "$$gofmt_out" ]; then \
	   echo "Files not formatted:"; echo "$$gofmt_out"; exit 1; \
	 fi
	@echo "--- go vet ---"
	go vet ./...
	@echo "--- layers ---"
	@bash scripts/layers.sh
	@echo "--- go test ---"
	@set -e; if [ "$(ALL)" = 1 ]; then pkgs=./...; untested=; else \
	   pkgs=$$(bash scripts/changed-packages.sh go); untested=$$(bash scripts/changed-packages.sh untested); \
	 fi; \
	 if [ -n "$$untested" ]; then echo "No local test for these files: $$untested; GitHub runs all tests before the merge."; fi; \
	 if [ -n "$$pkgs" ]; then echo go test $$pkgs; go test $$pkgs; elif [ -z "$$untested" ]; then echo "No Go package changed: ran no tests."; fi
	@echo "--- extension tests ---"
	@set -e; if [ "$(ALL)" != 1 ]; then \
	   touched=$$(bash scripts/changed-packages.sh extension); \
	   if [ -z "$$touched" ]; then echo "No extension file changed: ran no extension tests."; exit 0; fi; \
	 fi; \
	 if command -v node >/dev/null 2>&1; then node --test 'extension/*.test.js'; else echo "node is not installed; extension tests skipped"; fi
	@echo "--- changes ---"
	@bash scripts/release.sh fragments
	@echo "--- openapi ---"
	@tmp=$$(mktemp); \
	 $(BINARY) gen-api --out "$$tmp"; \
	 if ! diff -q api/openapi.yaml "$$tmp" > /dev/null 2>&1; then \
	   echo "api/openapi.yaml is stale; run '$(BINARY) gen-api' to regenerate"; \
	   diff api/openapi.yaml "$$tmp"; \
	   rm -f "$$tmp"; exit 1; \
	 fi; \
	 rm -f "$$tmp"
	@echo "--- dead code ---"
	@dead=$$(go run golang.org/x/tools/cmd/deadcode@v0.52.0 -test ./...) || { \
	   [ -z "$$dead" ] || echo "$$dead"; \
	   echo "The dead-code analyser did not run to completion; its error is above" >&2; exit 1; \
	 }; \
	 if [ -n "$$dead" ]; then echo "$$dead"; echo "Code above is reached by nothing, tests included; remove it"; exit 1; fi
	@echo "--- no comments ---"
	@gofiles=$$(git ls-files --cached '*.go' | grep -v 'testdata/' | grep -v 'web/dist'); \
	 if [ -n "$$gofiles" ]; then \
	   go run ./cmd/uncomment -l $$gofiles || { echo "Go files above contain comments; run 'make uncomment'"; exit 1; }; \
	 fi
	@if git ls-files --cached 'internal/db/migrations/*.sql' | xargs grep -l -- '--' 2>/dev/null | grep -q .; then \
	   git ls-files --cached 'internal/db/migrations/*.sql' | xargs grep -n -- '--'; \
	   echo "SQL migrations above contain -- comments" >&2; exit 1; \
	 fi
	@if git ls-files --cached 'internal/**/*.yaml' | grep -v '^api/openapi\.yaml' | xargs grep -lE '(^|[[:space:]])#' 2>/dev/null | grep -q .; then \
	   git ls-files --cached 'internal/**/*.yaml' | grep -v '^api/openapi\.yaml' | xargs grep -nE '(^|[[:space:]])#'; \
	   echo "YAML files above contain # comments" >&2; exit 1; \
	 fi
	@{ echo Makefile; git ls-files --cached '*.sh'; } | while read f; do \
	   tail -n +2 "$$f" | grep -qn '^[[:space:]]*#' && { \
	     tail -n +2 "$$f" | grep -n '^[[:space:]]*#' | sed "s|^|$$f:|"; \
	     echo "$$f contains # comment lines (not first-line shebang)" >&2; exit 1; \
	   } || true; \
	 done

budget:
	@bash scripts/budget.sh

clean:
	rm -rf bin/ .dev/
