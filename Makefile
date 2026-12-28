# MusicLib 开发常用命令（macOS / Linux 通用）。
# 构建产物一律写到 $(OUT)（默认临时目录），不进仓库。

OUT ?= $(patsubst %/,%,$(or $(TMPDIR),/tmp))/musiclib-build
SAMPLE_DIR ?= $(HOME)/music-samples/synthetic-album

.PHONY: help check fmt vet test race build build-linux build-web build-linux-web sample clean

help:
	@echo "make check           gofmt -l + go vet + go test（每次修改后必跑）"
	@echo "make race            CGO_ENABLED=1 go test -race"
	@echo "make build           本机二进制 -> $(OUT)/musiclib"
	@echo "make build-linux     linux/amd64 + linux/arm64（CGO_ENABLED=0）-> $(OUT)/"
	@echo "make build-web       构建 web/dist 并以 -tags embedweb 打入本机二进制 -> $(OUT)/musiclib"
	@echo "make build-linux-web 构建 web/dist 并以 -tags embedweb 打入 linux/amd64 + arm64 -> $(OUT)/"
	@echo "make sample          生成合成测试专辑 -> $(SAMPLE_DIR)"
	@echo "make clean           删除 $(OUT)"

check: fmt vet test

fmt:
	@out="$$(gofmt -l .)"; if [ -n "$$out" ]; then echo "gofmt 需要格式化:"; echo "$$out"; exit 1; fi

vet:
	go vet ./...

test:
	go test ./... -count=1

race:
	CGO_ENABLED=1 go test ./... -count=1 -race

build:
	CGO_ENABLED=0 go build -o $(OUT)/musiclib ./cmd/musiclib

build-linux:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o $(OUT)/musiclib-linux-amd64 ./cmd/musiclib
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o $(OUT)/musiclib-linux-arm64 ./cmd/musiclib

build-web:
	npm --prefix web run build
	CGO_ENABLED=0 go build -tags embedweb -o $(OUT)/musiclib ./cmd/musiclib

build-linux-web:
	npm --prefix web run build
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -tags embedweb -o $(OUT)/musiclib-linux-amd64 ./cmd/musiclib
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -tags embedweb -o $(OUT)/musiclib-linux-arm64 ./cmd/musiclib

sample:
	./scripts/make-synthetic-album.sh "$(SAMPLE_DIR)"

clean:
	rm -rf $(OUT)
