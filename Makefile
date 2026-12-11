VERSION ?= 1.0.0
LDFLAGS := -s -w -X flux-panel-ng/internal/agent/sysinfo.Version=$(VERSION) -X main.version=$(VERSION)
CGO := CGO_ENABLED=0

.PHONY: all web panel agent linux-amd64 linux-arm64 test clean

all: web panel agent

web:
	cd web && npm install && npm run build

panel:
	$(CGO) go build -buildvcs=false -trimpath -ldflags "$(LDFLAGS)" -o bin/flux-panel ./cmd/flux-panel

agent:
	$(CGO) go build -buildvcs=false -trimpath -ldflags "$(LDFLAGS)" -o bin/flux-agent ./cmd/flux-agent

linux-amd64: web
	$(CGO) GOOS=linux GOARCH=amd64 go build -buildvcs=false -trimpath -ldflags "$(LDFLAGS)" -o bin/flux-panel-linux-amd64 ./cmd/flux-panel
	$(CGO) GOOS=linux GOARCH=amd64 go build -buildvcs=false -trimpath -ldflags "$(LDFLAGS)" -o bin/flux-agent-linux-amd64 ./cmd/flux-agent

linux-arm64: web
	$(CGO) GOOS=linux GOARCH=arm64 go build -buildvcs=false -trimpath -ldflags "$(LDFLAGS)" -o bin/flux-panel-linux-arm64 ./cmd/flux-panel
	$(CGO) GOOS=linux GOARCH=arm64 go build -buildvcs=false -trimpath -ldflags "$(LDFLAGS)" -o bin/flux-agent-linux-arm64 ./cmd/flux-agent

test:
	go test -v ./...

clean:
	rm -rf bin/ web/dist/
