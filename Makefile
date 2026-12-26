VERSION ?= 0.14.0
BINARY  := bin/vpsdeck
LDFLAGS := -s -w -X github.com/shafiqnoorzai/vpsdeck/internal/config.Version=$(VERSION)

.PHONY: build run test vet fmt-check check release clean

build:
	@mkdir -p bin
	go build -trimpath -ldflags '$(LDFLAGS)' -o $(BINARY) ./cmd/vpsdeck

run: build
	VPSDECK_ADDR=127.0.0.1:18080 VPSDECK_DATA_DIR=$${VPSDECK_DATA_DIR:-/tmp/vpsdeck-dev} \
	VPSDECK_WEB_ROOT=$${VPSDECK_WEB_ROOT:-/tmp/vpsdeck-dev/www} VPSDECK_DRY_RUN=1 $(BINARY) serve

test:
	go test ./...

vet:
	go vet ./...

fmt-check:
	@test -z "$$(gofmt -l cmd internal web)" || (echo "gofmt needed:"; gofmt -l cmd internal web; exit 1)

check: fmt-check vet test

release:
	@rm -rf dist && mkdir -p dist
	@for arch in amd64 arm64; do \
		echo "building linux/$$arch"; \
		CGO_ENABLED=0 GOOS=linux GOARCH=$$arch go build -trimpath -ldflags '$(LDFLAGS)' -o dist/vpsdeck ./cmd/vpsdeck; \
		tar -czf dist/vpsdeck-linux-$$arch.tar.gz -C dist vpsdeck; \
		rm -f dist/vpsdeck; \
	done
	@cd dist && sha256sum vpsdeck-linux-*.tar.gz > checksums.txt && cat checksums.txt

clean:
	rm -rf bin dist
