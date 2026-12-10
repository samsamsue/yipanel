.PHONY: web build build-linux build-arm64 test dev clean

web:
	cd web && pnpm install && pnpm run build

build: web
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/ypanel ./cmd/ypanel

build-linux: web
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o bin/ypanel-linux-amd64 ./cmd/ypanel

build-arm64: web
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o bin/ypanel-linux-arm64 ./cmd/ypanel

test:
	go test -v ./...

dev:
	go run ./cmd/ypanel

clean:
	rm -rf bin/
