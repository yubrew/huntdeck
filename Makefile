VERSION ?= dev
LDFLAGS := -s -w -X github.com/yubrew/huntdeck/internal/version.Version=$(VERSION)
GOLANGCI_LINT ?= golangci-lint
# e.g. DOCKER_BUILD_FLAGS=--network=host on hosts without a docker0 bridge
DOCKER_BUILD_FLAGS ?=

.PHONY: build test lint vuln check docker release-image run fmt tidy clean

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/huntdeck ./cmd/huntdeck

test:
	go test -race -timeout 30m ./...

lint:
	go vet ./...
	$(GOLANGCI_LINT) run

vuln:
	govulncheck ./...

# Every check a change must pass. GitHub Actions runs it on pull requests
# and before an image is published (.github/workflows/check.yml).
check: lint test vuln

docker:
	docker build $(DOCKER_BUILD_FLAGS) --build-arg VERSION=$(VERSION) -t huntdeck:dev .

# The release image, with an SBOM and provenance attached, pushed to IMAGE
# as VERSION and latest. Run from a clean checkout of the tag being
# released; needs `docker login ghcr.io`. GitHub Actions publishes the same
# image for every version tag (.github/workflows/image.yml), so this is
# for releasing without it. Both platforms, as the workflow builds: arm64
# uses Chromium instead of Google Chrome for the login browser, and
# building the platform the host isn't needs emulation once per host:
#   docker run --privileged --rm tonistiigi/binfmt --install arm64,amd64
# e.g. BUILDER_FLAGS="--driver-opt network=host" on hosts without a docker0 bridge
BUILDER_FLAGS ?=
IMAGE ?= ghcr.io/yubrew/huntdeck
PLATFORMS ?= linux/amd64,linux/arm64
release-image:
	@case "$(VERSION)" in v[0-9]*) ;; *) echo "VERSION=vX.Y.Z, the tag being released" >&2; exit 1;; esac
	@test -z "$$(git status --porcelain)" || { echo "commit or stash first: the image is built from the checkout" >&2; exit 1; }
	docker buildx inspect huntdeck-release >/dev/null 2>&1 || docker buildx create --name huntdeck-release --driver docker-container $(BUILDER_FLAGS)
	docker buildx build --builder huntdeck-release $(DOCKER_BUILD_FLAGS) --platform $(PLATFORMS) \
		--build-arg VERSION=$(VERSION) --sbom=true --provenance=mode=max \
		--label org.opencontainers.image.source=https://github.com/yubrew/huntdeck \
		--label org.opencontainers.image.version=$(VERSION) \
		--label org.opencontainers.image.licenses=FSL-1.1-ALv2 \
		-t $(IMAGE):$(VERSION) -t $(IMAGE):latest --push .

run: build
	HUNTDECK_DATA_DIR=./data HUNTDECK_LISTEN=127.0.0.1:8080 ./bin/huntdeck serve

fmt:
	gofmt -w .

tidy:
	go mod tidy

clean:
	rm -rf bin
