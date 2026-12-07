FUZZ_TIME ?= 1m
FUZZ_FLAGS ?=

# The fuzz targets of each package, along with the tags needed to build them.
FUZZ_TARGETS = ./test/:gofuzz .:sha1cd_asmtest

export CGO_ENABLED := 1

# The hashing tests run a second time with SHA-NI off, so that CPUs with it
# also cover the AVX2 fallback that CPUs without it use.
.PHONY: test
test:
	go test -race -timeout 15s -tags sha1cd_asmtest ./...
	SHA1CD_TEST_NOSHANI=1 go test -race -timeout 15s -tags sha1cd_asmtest ./test/

.PHONY: bench
bench:
	go test -benchmem -run=^$$ -bench ^Benchmark ./...

# bench-compare compares the hashing benchmarks of the working tree against
# BASE on the same machine. The two builds run in turns, so that any drift
# over the run affects both of them alike. BASE is extracted into a new
# temporary directory, which also holds the results.
BASE ?= origin/main
export BASE
BENCH_COUNT ?= 8
BENCH_RANDOM = ^BenchmarkHashRandom$$/^(8|1024|8192)$$/^fragment(8|1024|8192)$$/^(sha1|sha1cd_native|sha1cd_generic)$$
BENCH_COLLISION = ^BenchmarkHashWithCollision$$/^fragment640$$/^sha1cd_(native|generic)$$
BENCHSTAT_VERSION = v0.0.0-20260709024250-82a0b07e230d

.PHONY: bench-compare
bench-compare:
	@set -e; base="$$(git rev-parse --verify --end-of-options "$$BASE^{commit}")"; \
	out="$$(mktemp -d)"; echo "comparing against $$base, results in $$out"; \
	mkdir "$$out/base"; \
	git archive "$$base" | tar -x -C "$$out/base"; \
	(cd "$$out/base" && go test -c -o "$$out/base.test" ./test/); \
	go test -c -o "$$out/head.test" ./test/; \
	for i in $$(seq $(BENCH_COUNT)); do \
		for v in base head; do \
			if [ "$$v" = base ]; then dir="$$out/base/test"; else dir=test; fi; \
			(cd "$$dir" && \
				"$$out/$$v.test" -test.run '^$$' -test.count 1 -test.bench '$(BENCH_RANDOM)' >> "$$out/$$v.txt" && \
				"$$out/$$v.test" -test.run '^$$' -test.count 1 -test.bench '$(BENCH_COLLISION)' >> "$$out/$$v.txt"); \
		done; \
	done; \
	go run golang.org/x/perf/cmd/benchstat@$(BENCHSTAT_VERSION) -filter '.unit:(sec/op OR B/s)' \
		base="$$out/base.txt" head="$$out/head.txt"

# go test only fuzzes a single target per invocation, so each one is run in
# turn for FUZZ_TIME.
.PHONY: fuzz
fuzz:
	@set -e; for entry in $(FUZZ_TARGETS); do \
		pkg="$${entry%%:*}"; tags="$${entry##*:}"; \
		listed="$$(go test -tags "$$tags" -list '^Fuzz' "$$pkg")"; \
		for target in $$(echo "$$listed" | grep '^Fuzz'); do \
			echo "fuzzing $$target in $$pkg for $(FUZZ_TIME)"; \
			go test $(FUZZ_FLAGS) -tags "$$tags" -run '^$$' -fuzz "^$$target"'$$' \
				-fuzztime=$(FUZZ_TIME) "$$pkg"; \
		done; \
	done

# Cross build project in arm/v7.
build-arm:
	docker build -t sha1cd-arm -f Dockerfile.arm .
	docker run --rm sha1cd-arm

# Cross build project in arm64.
build-arm64:
	docker build -t sha1cd-arm64 -f Dockerfile.arm64 .
	docker run --rm sha1cd-arm64

# Build with cgo disabled. Vetting every package (not just ./cgo) is what
# catches the cgo and non-cgo builds drifting apart in their exported API.
build-nocgo:
	CGO_ENABLED=0 go build ./...
	CGO_ENABLED=0 go vet ./...

# Run cross-compilation to assure supported architectures.
cross-build: build-arm build-arm64 build-nocgo

verify:
	git diff --exit-code
	go vet ./...
