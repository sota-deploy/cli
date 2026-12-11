VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo "none")
LDFLAGS  = -ldflags "-s -w -X github.com/sota-io/sota-cli/internal/cmd.version=$(VERSION) -X github.com/sota-io/sota-cli/internal/cmd.commit=$(COMMIT)"

# sha256sum on Linux (the release runner), shasum on macOS.
SHA256 = $(shell command -v sha256sum >/dev/null 2>&1 && echo sha256sum || echo "shasum -a 256")

.PHONY: build build-all checksums install clean

build:
	go build $(LDFLAGS) -o bin/sota ./cmd/sota/

install:
	go build $(LDFLAGS) -o $(GOPATH)/bin/sota ./cmd/sota/

# Every release binary plus bin/checksums.txt. The release workflow of
# sota-deploy/cli runs this target and uploads bin/*; install.sh and
# install.ps1 check the download against checksums.txt.
build-all:
	rm -f bin/sota-* bin/checksums.txt
	CGO_ENABLED=0 GOOS=linux   GOARCH=amd64 go build $(LDFLAGS) -o bin/sota-linux-amd64         ./cmd/sota/
	CGO_ENABLED=0 GOOS=linux   GOARCH=arm64 go build $(LDFLAGS) -o bin/sota-linux-arm64         ./cmd/sota/
	CGO_ENABLED=0 GOOS=darwin  GOARCH=amd64 go build $(LDFLAGS) -o bin/sota-darwin-amd64        ./cmd/sota/
	CGO_ENABLED=0 GOOS=darwin  GOARCH=arm64 go build $(LDFLAGS) -o bin/sota-darwin-arm64        ./cmd/sota/
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build $(LDFLAGS) -o bin/sota-windows-amd64.exe   ./cmd/sota/
	CGO_ENABLED=0 GOOS=windows GOARCH=arm64 go build $(LDFLAGS) -o bin/sota-windows-arm64.exe   ./cmd/sota/
	$(MAKE) checksums

checksums:
	cd bin && $(SHA256) sota-* > checksums.txt

clean:
	rm -rf bin/
