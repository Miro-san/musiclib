# 在 macOS 上开发 MusicLib

当前主力开发环境：**macOS（Apple Silicon, arm64）直接开发**；部署目标仍是 Linux NAS（linux/amd64、linux/arm64）。
macOS 上的通过只代表开发机验证，**交叉编译成功不代表 NAS 已实机运行通过**。

## 1. 一次性准备

```bash
brew install go ffmpeg     # Go 版本需 ≥ go.mod 中的 go 指令（当前 1.27.5）；ffmpeg 自带 ffprobe
go version                 # go1.27.5 darwin/arm64
ffprobe -version | head -1
```

可选：`git config user.name / user.email`（仓库级或全局）。`-race` 需要 Xcode Command Line Tools（`xcode-select --install`）。

## 2. 获取依赖并验证

```bash
go mod download && go mod verify
make check          # gofmt -l . / go vet ./... / go test ./...
make race           # 可选：竞态检测
make build-linux    # NAS 交叉编译，产物写到 $TMPDIR/musiclib-build/
```

`make help` 查看全部目标。不使用 make 时，直接执行 `gofmt -l .`、`go vet ./...`、`go test ./... -count=1`（见 `README.md`「快速开始」）。

## 3. 本地试跑（合成样本）

真实音乐目录未经批准不得访问。手动试跑用合成专辑：

```bash
make sample                                   # 生成 ~/music-samples/synthetic-album（已存在则拒绝）
make build
mkdir -p /tmp/musiclib-archive
$TMPDIR/musiclib-build/musiclib plan --dir ~/music-samples/synthetic-album \
  --archive-root /tmp/musiclib-archive --out /tmp/musiclib-proposal.json
$TMPDIR/musiclib-build/musiclib apply --plan /tmp/musiclib-proposal.json   # dry-run
```

`--out` 拒绝覆盖已存在文件，重跑前先删除旧提案。验证退出码请用构建产物，`go run` 会把非零码显示为 1。

## 4. 真实夹具集成测试（可选）

5 个集成用例依赖原 VM 上的只读测试专辑（固定文件名，如 `01. 雨 (Intro).m4a`），未设置环境变量时自动 SKIP：

```bash
MUSICLIB_TEST_ALBUM=$HOME/music-samples/songdongye-zaixiangxiang go test ./... -count=1
```

在 Mac 上需先把该样本目录（含 `songdongye-zaixiangxiang.sha256`）从 VM 只读复制到 `~/music-samples/`，复制后用 `shasum -a 256 -c` 核对。合成样本不能替代这些用例。

## 5. macOS 注意事项

- 文件系统默认**大小写不敏感**（APFS），与 NAS 的 ext4/btrfs 不同；`localfs` 的归档冲突检查已按大小写不敏感比对，但涉及路径行为的改动仍需在 Linux 上复核。
- `sha256sum` 在 macOS 上用 `shasum -a 256` 代替。
- 工作区路径若含空格（例如 `Antigravity /`），shell 中请加引号。

## 6. 独立数据目录（推荐）

将运行态数据（账本、封面、查库缓存、备份、日志、诊断报告、WAL/指纹状态）迁出 Git 仓库，避免误提交或污染工作区：

```bash
export MUSICLIB_DATA_DIR="$HOME/MusicLibData"
$TMPDIR/musiclib-build/musiclib init --data-dir "$MUSICLIB_DATA_DIR" --with-backup
$TMPDIR/musiclib-build/musiclib serve --data-dir "$MUSICLIB_DATA_DIR" --addr 127.0.0.1:8080
# 若只读挂载或无需文件日志，可显式关闭：
$TMPDIR/musiclib-build/musiclib serve --data-dir "$MUSICLIB_DATA_DIR" --log-file off
```

目录约定与优先级细则见 [branches/ops-diagnostics.md](branches/ops-diagnostics.md)。
