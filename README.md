# MusicLib

个人音乐收藏管理系统。底层 Core 用 Go 自研，SQLite 作为唯一收藏账本，原始音乐文件只读、绝不修改或删除；目标是部署到 Linux NAS（linux/arm64 与 linux/amd64）。

当前状态：**DEV-002 工程初始化**，只有最小可运行的 `version` 命令，尚未实现任何收藏业务。

## 模块路径说明

当前 `go.mod` 使用占位模块路径 `example.com/musiclib`。正式远程仓库地址确定后，需要：

1. 修改 `go.mod` 中的 `module` 行；
2. 更新仓库内所有 import 路径；
3. 更新本 README 的说明。

## 目录结构

```
cmd/musiclib/        可执行程序入口（仅 version / --version）
internal/core/       领域模型与业务规则（自研 Go）
internal/storage/    SQLite 持久化（唯一收藏账本）
internal/adapters/   外部系统接入隔离层
docs/                架构与产品文档
```

## 常用命令

```bash
gofmt -l .
go vet ./...
go test ./...

# 跨平台纯 Go 构建（产物写到临时目录）
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /tmp/musiclib-amd64 ./cmd/musiclib
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o /tmp/musiclib-arm64 ./cmd/musiclib

# 运行
go run ./cmd/musiclib version
go run ./cmd/musiclib --version
```

## 文档

- [AGENTS.md](AGENTS.md)：开发规则与交付要求
- [docs/PRODUCT.md](docs/PRODUCT.md)：已确认的产品目标（v0.5 Word 为基线）
- [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)：已批准架构与待 DEV-003 决定的事项
