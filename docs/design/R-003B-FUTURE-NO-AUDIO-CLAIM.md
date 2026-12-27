# R-003b 后续边界说明：实体唱片无音频文件的认领路径（设计约束，非本 PR 实现）

- 状态：设计说明（PR #22 收口，Miro 2026-12-26 23:10 第 4 点）；**不扩功能**，只确认数据模型与 Core 合同不封死后续“扫码/纯元数据认领”。
- 范围：R-003b（PR #22）仍只从已扫描专辑发起（`plan --dir <专辑目录> --collect ...`）；本文不改变该范围、不改 schema、不改 CLI。

## 1. 结论（不封死的现状证据）

1. **数据模型不依赖音频文件**：`collection_items`（001_initial.sql:92-108）只有 `id`、`release_id`、`kind`、可选 acquisition 字段、`notes`、`version`、时间戳；**没有** 文件/数字副本/存储位置列，也没有指向文件表的 FK/NOT NULL。实体唱片（`kind='physical'`）今天就可以在没有音频文件的情况下存在于 `collection_items`，无需任何 schema 改动。
2. **文件/数字副本在别的概念层**：数字副本、文件、存储位置属于后续 R-004/R-005（仍未授权、未实现），`collection_items` 只表达“拥有事实”。现有 `collection_items` 注释亦写明“抓轨不产生本表行；kind 创建后不可变”（001_initial.sql:109）。
3. **审计证据是版本化 JSON，而不是固定列**：`collection_claim_decisions.evidence_json` 的库级约束只是 `json_valid(evidence_json) AND json_type(evidence_json) = 'object'`（002，v0.2 最小 Diff）；证据内部有 `"schema":"evidence/v1"`，由 storage 校验器按 schema 版本分派。未来 `evidence/v2`（如 `source: {kind:"manual"|"barcode"|"scan", ...}`，无 `files`）可存入同一张表，**不需要**改 002 表结构，也不会破坏既有 v1 审计行。
4. **Core 的收藏不变量不依赖源文件**：`internal/core/claim.go` 的 claim 校验/计数/版次解析/年份确认/`claim_ordinal` 等只依赖 release 状态、同类计数与 claim 字段，不读取 `Proposal.Sources` 来决定 claim 是否合法；当前“必须来自已扫描专辑（且有源文件 SHA-256）”是 **app/plan 入口 + storage evidence/v1 合同** 的限制，不是数据模型或 Core 的不变量。
5. **幂等/审计/事务与文件无关**：`idempotency_keys(scope='r003b.claim', key=claim_id)`、`collection_claim_decisions`（append-only 触发器）、`new_pending` 同事务建目录实体→item→audit→idem 的顺序均不依赖文件；未来无音频认领可复用同一事务路径。

## 2. 未来路径（示意；需另行设计/授权，本 PR 不实现）

- **入口**：新增独立入口（例如 `plan --claim-only ...` 或未来 HTTP/CLI 表单），输入为人工/扫码得到的元数据（artist、title、year、可选 label/catalog/barcode/country/format）与 `--collect physical` 等 claim 参数；不要求 `--dir` 音频目录。
- **Core**：复用同一 claim 构建/校验器（claim 字段、release_resolution、new_pending、existing_pending、year mismatch 确认、计数与 ordinal），仅新增“元数据来源 → Release 候选/新 Release 草案”的适配器（Adapter 只供证据/候选；Core 仍管身份与不变量）。
- **证据**：新增 `evidence/v2` schema，至少包含 `claim`/`proposal`/`release_snapshot`/`year_mismatch` 与 `source` 的显式来源变体（如 `{"kind":"manual","entered_fields":[...]}` / `{"kind":"barcode","barcode":"..."}` / `{"kind":"scan","scan_session":"..."}`），**不要求** `source.files`；路径脱敏规则继续适用。evidence/v1 校验保持原样（`source.files` 非空仅对 v1）。
- **Storage**：`WriteCollectionClaim` 按 `evidence.schema` 分派校验，002 表/触发器/幂等键不变；如需新增 `proposals/v3`（无 sources 的提案）须作为新 schema 版本引入，保持 v1/v2 哈希与行为回归不变。
- **不变量**：`pending_confirmation` 仍不可被界面/AI 自动升级；自动匹配仅在唯一 confirmed 候选时允许；任何新入口必须走同一 Core 校验与 Storage 事务/审计。

## 3. 本轮保护措施（已落地）

- 002 表结构没有 `sources`/`files` 依赖（`collection_items`、`collection_claim_decisions` 均无文件列/FK）。
- `evidence_json` 使用版本化 JSON + 仅 `json_valid/json_type='object'` 的库级 CHECK，留出 `evidence/v2` 扩展空间，无需改表。
- Core claim 不变量与 Storage 事务/幂等/审计不依赖源文件；仅 app/plan 入口与 evidence/v1 合同要求扫描源文件（后续入口另建，不改写 R-003b 现有行为）。
- 测试基线保留 v1/v2 黄金哈希与控制流程，确保未来新增 v3 不破坏既有提案。

## 4. 明确未做（仍不授权）

- 本 PR 不新增无音频认领入口、不实现扫码/条码/纯元数据 UI、不修改 Core/CLI 现有行为、不新增迁移、不触碰真实音乐文件或真实收藏库。
- 后续若 Owner 批准上述路径，将作为独立设计/实现切片（建议随 Gallery + 手机扫码阶段一起规划），不夹带进 PR #22。
