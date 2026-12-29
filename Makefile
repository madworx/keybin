.PHONY: upgrade-deps all

DIST_DIR := dist

all:	dist/server dist/client

GO := CGO_ENABLED=0 go
TEMPLS := $(shell find -name '*.templ')
TEMPLS_GO := $(patsubst %.templ,%_templ.go,$(TEMPLS))
GODEPS := $(shell find . -name '*.go') $(TEMPLS_GO) .gomodtidy Makefile

$(DIST_DIR):
	mkdir -p $(DIST_DIR)

$(DIST_DIR)/client: $(wildcard cmd/client/*.go) $(GODEPS) | $(DIST_DIR)
	$(GO) build -o $@ ./cmd/client

$(DIST_DIR)/benchmark: $(wildcard cmd/benchmark/*.go) $(GODEPS) | $(DIST_DIR)
	$(GO) build -o $@ ./cmd/benchmark

$(DIST_DIR)/server: $(wildcard cmd/server/*.go) $(GODEPS) | $(DIST_DIR)
	$(GO) build -o $@ ./cmd/server

$(DIST_DIR)/server-coverage: $(wildcard cmd/server/*.go) $(GODEPS) | $(DIST_DIR)
	$(GO) build -cover -o $@ ./cmd/server

$(DIST_DIR)/client-coverage: $(wildcard cmd/client/*.go) $(GODEPS) | $(DIST_DIR)
	$(GO) build -cover -o $@ ./cmd/client

$(DIST_DIR)/benchmark-coverage: $(wildcard cmd/benchmark/*.go) $(GODEPS) | $(DIST_DIR)
	$(GO) build -cover -o $@ ./cmd/benchmark

%_templ.go: %.templ
	templ generate -f $<

upgrade-deps:
	go get -u ./...

GO_FILES := $(shell find . -name '*.go')
.test-unit: $(GO_FILES)
	$(GO) test -v ./...
	@touch $@
.PHONY: test-unit test
test-unit: .test-unit
test: test-unit

.PHONY: test-e2e
test-e2e:
	PYTHONPATH=e2e_tests robot --prerunmodifier resources.GoTestListener.GoTestSuiteBuilder -d e2e_tests/results e2e_tests

go.mod:
	$(GO) mod init github.com/madworx/keybin

go.sum: go.mod
	$(GO) mod tidy
	touch go.sum

.gomodtidy: go.sum
	@touch .gomodtidy

e2e_tests/resources/freetsa-cacert.pem:
	curl -o "$@" "https://freetsa.org/files/cacert.pem"

%.tsr: %
	openssl ts -query -data "$<" -no_nonce -sha512 -cert | \
	curl -H "Content-Type: application/timestamp-query" \
		--data-binary "@-" "https://freetsa.org/tsr" > "$@" && \
	make tsr-validate file="$<" || (rm -f "$@"; false)

tsr-validate:	$(file).tsr	e2e_tests/resources/freetsa-cacert.pem
	@openssl ts -verify -CAfile "e2e_tests/resources/freetsa-cacert.pem" \
		-data "$(file)" -in "$<"

# Idea: Target that runs benchmarking tool on previous commit with logged statistics
# and compares the results with results from current commit. It then logs these
# results into a markdown file in a human readable format. Results could be written
# to raw JSON file and then a script to crunch that to markdown could be written.
# memory allocated, memory peak, memory allocations.
# time per request per op (index, uuid GET, key get, data get, data put, key put).
# number of parallell workers. time of start. total runtime. number of requests.

lint-all: ## Run all linting tasks
lint-all: lint-go lint-robot

.PHONY: lint-go
lint-go: .lint-go.done ## Run Go code linting
.lint-go.done: $(GO_FILES)
		staticcheck ./...
		@if [ ! -z "$$(gofumpt -d -e .)" ] ; then \
				echo "gofumpt found issues:" ; \
				gofumpt -d -e . ; \
				exit 1 ; \
		fi
		touch $@

.PHONY: lint-robot
lint-robot: ## Run Robot Framework linting
		PYTHONPATH=e2e_tests robot --prerunmodifier resources.GoTestListener.GoTestSuiteBuilder -d e2e_tests/results --dryrun ./e2e_tests
		robocop check --configure LEN04.max_len=50 --configure LEN06.max_calls=20 ./e2e_tests || true

# Vulnerabilities in the Go standard library and in dependencies, that are
# reachable from our code. Unlike a Grype directory scan, this takes the Go
# toolchain version into account.
.PHONY: vuln-check
vuln-check: $(TEMPLS_GO) ## Run govulncheck on the Go code
		govulncheck ./...

# Fuzz the parser for uploaded keys. New inputs that make it fail are saved
# in internal/crypto/testdata/fuzz, and are then run by "make test" as well.
FUZZTIME ?= 1m
.PHONY: fuzz
fuzz: ## Fuzz the PGP key parser (FUZZTIME=1m per fuzz test)
		$(GO) test ./internal/crypto -run '^$$' -fuzz '^FuzzParsePublicKey$$' -fuzztime $(FUZZTIME)
		$(GO) test ./internal/crypto -run '^$$' -fuzz '^FuzzParsePublicKeyPackets$$' -fuzztime $(FUZZTIME)

# Vulnerability scanning with Grype
.PHONY: vuln-scan
vuln-scan: ## Run vulnerability scan on source code and dependencies
		grype dir:. --fail-on=medium --output table

.PHONY: vuln-scan-json
vuln-scan-json: ## Run vulnerability scan and output JSON report
		@mkdir -p e2e_tests/results
		grype dir:. --fail-on=medium --output json > e2e_tests/results/grype-report.json