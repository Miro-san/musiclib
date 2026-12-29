# 收藏快照 catalog_snapshot/v1

`musiclib export-catalog --db ledger.db` 将一份 UTF-8 JSON 写到 stdout，末尾带换行。加 `--out catalog.json` 时 stdout 为空。诊断只写 stderr，失败返回非零。无需网络，不调用外部候选源，不做匹配、绑定或迁移。

## 示例

```json
{
  "schema_version": "catalog_snapshot/v1",
  "generated_at": "2026-12-29T06:00:00Z",
  "item_count": 3,
  "discogs_id_coverage": 1,
  "releases": [
    {
      "release_id": "r1",
      "title": "Example",
      "release_year": 1999,
      "release_status": "confirmed",
      "catalog_no": "A-01",
      "barcode": "00102",
      "external_ids": [
        {"provider": "discogs_master", "external_id": "707"},
        {"provider": "discogs_release", "external_id": "101"}
      ],
      "artists": [
        {"artist_id": "a1", "canonical_name": "Alpha", "display_name": "甲", "aliases": ["A", "Alpha Band"]}
      ],
      "owned_items": [
        {"kind": "digital", "format": "flac", "count": 1, "note_hint": ""},
        {"kind": "physical", "format": "vinyl", "count": 2, "note_hint": "has_note"}
      ]
    }
  ]
}
```

## 字段与计数

- `schema_version` 固定为 `catalog_snapshot/v1`。`generated_at` 为 UTC RFC3339 秒级生成时间。比对内容时排除此字段。数组始终存在，无记录用 `[]`。字符串按二进制升序排列，无区域设置依赖。读取方可忽略未知字段，破坏性变更需另起版本。
- `releases` 按 `release_id` 升序。包含至少一件 `collection_items.status = 'active'` 的发行，保留 `confirmed` 与 `pending_confirmation`。`release_year` 为整数或 `null`。缺失目录号和条码输出空字符串，保留前导零。ID 一律为字符串。
- `item_count` 为活跃藏品件数，等于所有 `owned_items[].count` 之和。按 K2 每件只计一次。同版两件实体算两件。抓轨、转码、备份、存储位置均不增加件数。独立数字藏品即使尚无文件也算一件。
- `owned_items` 按 `(kind, format)` 分组并升序输出。实体取发行格式，去两端空白并转小写，`LP` 归为 `vinyl`，`Compact Disc` 归为 `cd`，`MC` 归为 `cassette`，缺失用 `unknown`。数字藏品优先取其非抓轨拷贝中一致的格式摘要，缺失时参考发行格式。已知编码如 `flac` 保留，冲突或无法识别时用 `digital`。`note_hint` 在组内有藏品备注时为 `has_note`，否则为空字符串。省略原文、价格、位置、文件路径、来源证据与审计记录。
- `external_ids` 只收录 `entity_type = 'release'` 且 `status = 'active'` 的非空映射，按 `(provider, external_id)` 升序。`discogs_id_coverage` 为拥有 `discogs_release` 或 `discogs_master` 的发行数除以导出的发行总数，范围 [0,1]。双 ID 仅命中一次，空库为 0。B4 返回的 `master_id` 只是候选证据，不自动成为账本映射。
- `artists` 按 `artist_id` 去重、升序。`canonical_name` 为标准名。`display_name` 使用个人显示偏好，缺失时回退到标准名。`aliases` 为去重后升序的别名字符串，包含个人别名。快照仍属私人收藏数据。

## 读写边界

使用 `storage.OpenQueryOnly` 的 `ImmutableSnapshot` 模式和同一只读事务。导出前须正常关闭写入者并在导出期间保持账本静止。主库不存在、版本不匹配、存在 WAL / SHM 等情况会拒绝导出，以免创建辅助文件或漏读已提交事务。请正常关闭相关进程，勿手工删除 SQLite 辅助文件。此约束不改变 `serve` 的实时读取模式。

`--out` 要求新的文件名。先在同一目录创建私有临时文件，写入、同步和关闭后以原子方式发布。目标存在（含软链接）、路径是 SQLite 辅助文件名或文件系统不支持排他原子移动时返回错误，保留已有文件。
