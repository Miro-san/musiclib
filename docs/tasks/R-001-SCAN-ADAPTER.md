# R-001 任务卡（草案）：扫描只读夹具与本地标签探测

- **状态**：**Done**（PR #5 已合并，merge commit `27862aee6519a4b29010c86c950ca61a2045e1ab`；报告见 `docs/reports/R-001.md`）
- **日期**：2026-12-26
- **所属**：真实音乐闭环最小纵向切片（S1 扫描 + 只读探测）
- **前置**：Miro 13:30 批准的 Q-A–Q-G 第一版；R-001 为只读阶段，不写库/不复制/不改文件
- **依赖**：DEV-005（Done）；本卡只新建 `internal/adapters/localfs` 与 Core 类型，核心规则不含业务写入

## 0. v0.5 对齐

- **v0.5 目标**：P2 / Slice 4「安全归档」的只读输入层（与 Slice 3 实体–数字文件关联共用扫描能力）。
- **用户可完成的操作/演示**：对隔离测试专辑做只读扫描，得到 11 首曲目、封面与标签摘要（后续配合 `plan` 展示）；不改任何文件。
- **是否改变产品规则**：否（只读，遵循原件不变与不联网第一阶段基线）。

## 1. 目标

对**单个显式传入的目录**（只读）做最小扫描：

1. 列出目录内文件（不递归子目录；v1 可直接读取）
2. 识别音频文件（`.m4a`/`.flac`/`.mp3` 等，扩展名表可配置）与封面文件（`cover.jpg`/`folder.jpg`）
3. 通过本机 `ffprobe` **只读**探测标签与基础元数据（title/artist/album/date/track/disc、时长、声道/采样率）
4. 输出 Core 类型：`AlbumCandidate`（目录、封面路径、曲目列表）与 `TrackCandidate`（路径、扩展名、原始标签、探测状态）
5. 依赖缺失/探测失败：可理解错误（说明缺 `ffprobe` 或某文件无法解析），不崩溃、不猜测

## 2. 明确不做

不做标签写入、不做复制/重命名/移动、不联网、不读真实曲库目录（只用样本夹具副本）、不改 DB、不做完整插件框架。

## 3. 约束与设计要点

- 源文件只读；本卡所有写入仅在 `t.TempDir()` 测试夹具有限发生。
- `ffprobe` 通过可替换的 Pinger 接口抽象（首版命令实现）；路径查找支持环境变量/配置，缺失时返回明确错误（Q-D）。
- 标签字段只读原始值，规范化处理留给 R-002；非法编码/缺字段记录为 `missing`，不自动填造。
- 不新增第三方依赖（如后续要改用 Go 标签库需另行批准）。
- 样本夹具：`/home/superbrick/music-samples/songdongye-zaixiangxiang/`（11 m4a + cover.jpg + 歌词 zip，只读）。

## 4. 验收标准

1. `gofmt -l .` 空；`go vet ./...` 过；`go test ./... -count=1 -v` 全过；`-race` 过。
2. 对样本夹具扫描：得到 11 个 TrackCandidate（顺序按文件名/曲目号确定）、1 个封面候选、压缩包不当作音频；每首标签可读（如 01: title=雨 (Intro), album=再想想, artist=宋冬野, track=1/11, date=2026-06-29）。
3. 缺失 `ffprobe`（PATH 清空/可替换 Pinger 返回错误）→ 明确错误，不 panic。
4. 源文件前后 SHA-256 一致（没有意外写入）；测试不修改样本夹具。
5. 不修改 `internal/storage`、`001_initial.sql`、`cmd/`；不新增依赖。

## 5. 易用性验收（下一轮评审口径，Miro 13:30）

- 当 `ffprobe` 缺失时，错误提示能告诉用户缺什么、如何装/如何配置；
- 扫描输出简短摘要（候选数、无法解析文件列表与原因）可由 `plan` 展示。

## 实施记录（Worker + Leader，2026-12-26）

- **实现 commit**：`759ff2a803ca002f18491ff08699883e675c0530`（`feat(scan): R-001 read-only local album scan with ffprobe tag probe`）
- **新增**：`internal/core/scan.go` + `scan_test.go`；`internal/adapters/ffprobe/probe.go` + `probe_test.go`；`internal/adapters/localfs/scan.go` + `scan_test.go` + `scan_integration_test.go`；README 更新；报告 `docs/reports/R-001.md`
- **行为**：单目录只读扫描（非递归、不跟随符号链接、根目录为符号链接明确拒绝）；`ffprobe` 只读探测（`$MUSICLIB_FFPROBE` 或 PATH，缺依赖错误含安装/配置提示）；标签归一化（排序键 + 固定别名优先级，确定性）；缺失字段与 `ProbeError` 记录；歌词 zip 与 .lrc 进 `Skipped`（暂不处理，待 Copilot D10-lyrics 决策）
- **独立审查**（无 Blocker，2 Major + 若干 Minor 已修）：归一化确定性；集成测试改仅用 `MUSICLIB_TEST_ALBUM`（未设 skip、已设缺失 fail），覆盖全部 fixture 文件 SHA-256 + mtime；stderr 4KiB 限长 + rune 截断 UTF-8；ctx 取消错误与 `WaitDelay=500ms`；探测前 `Lstat` 复检防换链；`-` 开头路径加 `./`；去除 `--`、`day` 别名与 NaN/Inf duration；根目录 Lstat 拒符号链接
- **门禁**：`gofmt` 空；`go vet` 过；`MUSICLIB_TEST_ALBUM=... go test ./... -count=1 -v` → **179 PASS / 0 FAIL / 0 SKIP**（main 161 → +18）；`-race` 通过；`ffprobe` 包 `-count=5 -race` 通过；amd64/arm64 build 成功；未改 `001_initial.sql`/`go.mod`/`go.sum`/`cmd/`/`internal/storage/`
- **状态**：PR #5 已合并（merge commit `27862aee6519a4b29010c86c950ca61a2045e1ab`）；R-001 复审修复已复审通过；R-002 在独立分支 `feat/R-002-proposal`（PR #6，base 已调整为 main）；写入型 R-003–R-005 与 DEV-006 仍未启动

## PR #5 复审修复记录（Miro 14:11 Changes Requested；Leader 复核）

- **P1 标签别名兼容**：`NormalizeTags` 补 `track/tracknumber/track_number/tracknum` 与 `disc/disk/discnumber/disc_number`（规范键优先）；新增跨容器回归测试（M4A/MP3/FLAC 原始标签 vs 规范化，raw 不被改写）
- **P2 扫描中途取消**：`ScanAlbum` 在 `Probe` 返回后检查 `ctx.Err()`，非空返回 `%w` 取消错误（不再进入 `ProbeError` 正常返回）；新增中途取消测试（含 prober 返回 nil 错误仍按取消处理、停止后续探测）
- **文档更正**：ffprobe 命令去掉 `--` 匹配真实调用；D10 歌词明示为待决策默认非永久规则；补充安全前提（受信任目录、上级路径 symlink 不保证、TOCTOU 残余、并发修改、stdout 上限列为后续）；报告/卡片状态同步
- **门禁**：`MUSICLIB_TEST_ALBUM=... go test ./... -count=1 -v` → **181 PASS / 0 FAIL / 0 SKIP**（179+2）；`-race` 通过；amd64/arm64 build 成功；修复 commit `0717895d5e7ec9471768f27f74e985a4fb8a2df9`
