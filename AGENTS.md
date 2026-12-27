# MusicLib 开发规则（AGENTS.md）

本文件约束所有参与 MusicLib 开发的人与 AI Agent。Owner（Miro Yang）的明确指令优先于本文件；与文档冲突时停止并报告。

开工前先读：[docs/ROADMAP.md](docs/ROADMAP.md)（做什么）→ [docs/CORE.md](docs/CORE.md)（内核边界）→ [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)（放在哪）。

## 1. 核心原则

- **内核 → 分支**：内核只管收藏账本（见 `docs/CORE.md`）。新功能默认做成分支；要改内核实体、不变量或接口，必须先提案并经 Owner 批准，记入 `docs/DECISIONS.md`。
- **内核纯净**：`internal/core` 只放纯规则，不做 IO / DB / 网络，不放展示文案；不 import storage / adapters / branches。
- **分支契约**：分支只通过内核应用服务读写账本，不直接写内核表；分支自有表带前缀；内核表不引用分支表。
- **SQLite 是唯一收藏账本**；外部系统、AI 只提供候选与证据。
- **外部能力隔离**：文件系统、ffprobe/ffmpeg、外部 API 只能经 `internal/adapters`。
- **标准库优先**：新增第三方依赖必须先提案并等待批准。
- **原始文件不可修改**：对真实音乐文件只读；绝不修改、移动、重命名或删除。未经批准不访问真实音乐目录；测试用合成样本或 `t.TempDir()`。

## 2. 决策与边界

- 未知业务规则必须提案并等待批准，不猜测、不擅自冻结数据模型。
- 禁止未经授权的删除、覆盖、推送：不覆盖已有文件/目录；不创建远程仓库；不执行 `git push`，除非 Owner 要求。
- 不修改系统配置、不安装非必要软件。
- 不做微服务、不做运行时插件框架；小任务迭代。

## 3. 工程要求

- 新增或修改代码必须附带测试，并通过 `make check`（`gofmt -l .` 无输出、`go vet ./...`、`go test ./...`）。
- 构建显式 `CGO_ENABLED=0`；涉及构建的改动跑 `make build-linux`（linux/amd64 + linux/arm64）。
- 构建产物放临时目录，不提交。
- 文档区分"已决定"与"待决"；边界、目录、迁移变化时同一 PR 同步 `docs/`。

## 4. 每次任务的交付

任务结束时（写在 PR 描述或回复中，不单独建报告文件）：

- 改动的文件清单与 Git 分支
- 执行的检查命令及结果摘要
- 本地 commit hash（如有）
- 是否新增第三方依赖或 CGo
- 未解决问题与需要 Owner 决定的事项
