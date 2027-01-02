# B4 外部候选源

状态为适配层首版。目标是回答“还可能缺哪张录音室专辑”“这次录音演奏了哪些作品”“手里这张碟可能是哪一版”。所有结果都需要核实。

## 输入与返回值

代码在 `internal/adapters/lookup`。对外请求只写独立本地文件缓存，绝不直接写入 SQLite 账本或修改原始音频，也不会把唯一命中当成确认。除下述 MusicBrainz / Discogs 候选查询外，该适配层亦承接按需封面下载（`cover_fetch.go`，供 `intake` 使用）、LRCLIB 歌词查询（`lrclib.go`）与可选的 OpenAI 兼容歌词批量翻译（`translate.go`，仅在显式运行 `musiclib gallery enrich-batch --translate-lang` 且配置 `MUSICLIB_TRANSLATE_*` 环境变量时触发，支持 `--offline` 纯缓存读取且绝不覆写人工译文）。

| 方法 | 结果与口径 |
| --- | --- |
| `NewMusicBrainzClient(opts).GetArtistStudioDiscography(ctx, artistMBID)` | `StudioDiscography` 含 `Albums` 和逐页 `Evidence`。按艺人浏览 release-group，每页上限 100，依据实际返回条数翻页，按组 MBID 去重。保留标题、组 MBID、首发日期原精度。只收明确的 Album 且 secondary-types 是空数组，排除合辑、现场、原声、混音、EP、Single 及分类缺失项。 |
| `GetReleaseGraph(ctx, releaseMBID)` | `ReleaseGraph.Tracks` 按介质和曲序保留原编号。每轨关联 `Recording`、演职关系和零到多个 `Work`。每个作品可有多组目录编号和独立作者。一次拉取两层关系，无逐曲请求。 |
| `NewDiscogsClient(opts, token).SearchReleases(ctx, DiscogsQuery)` | 三选一，条码字符串、目录号与厂牌、艺人与标题。只请求 release。单页最多 100 条，`Page` 默认 1，调用方按 `Pages` 翻页。保留同条码的各个版次，按上游顺序筛出有明确实体介质的候选。空页仍可能有后页。 |
| `GetRelease(ctx, id)` | 单个 Discogs Release。保留厂牌与目录号配对、发行市场、年份、载体数量与描述、曲目及子轨、艺人、演职、说明、标识码、压片厂线索和主图 URL。可用 ID 查原始详情，不根据标题合并。 |

两个构造函数均返回客户端和 error。所有方法都返回结果和 error。无数据与查询失败须分开处理。

- `recording_year` 只取 performance 关系中能确定的同一年。跨年、冲突、缺失均不填。发行年和首次发行年不能代替录音年。独奏等属性保留在对应艺术家关系上。
- `catalogue_system`、`catalogue_number` 优先读 Catalogue 系列关系的 number。缺失时从作品标题提取 BWV、Op.、K. 等线索并标明来源。没有把作品名、目录号或人名当作唯一键。
- Discogs 的 `country` 是发行市场。只有明确的 Other / Pressing Country 标识才填写 `pressing_country`，相互冲突时留空。保留 Pressed By、Matrix / Runout 等证据供手核。实体介质白名单可能漏掉罕见制式。
- `Evidence` 含 provider、请求 URL、UTC 抓取时间、是否命中缓存、原响应 SHA-256 和 `RawJSON`。需要逐字节复核时使用原始字节，重新编码 JSON 可能改变空白。结果里含检索线索，避免整份写入日志。

## 请求、限速与失败

- MusicBrainz 在进程内共用 1.1 秒最小间隔，涵盖 tidy、分页、重试与多个客户端。User-Agent 带应用版本和项目联系地址。多进程共用出口仍需调用方协调。
- Discogs 在进程内共用 3 秒最小间隔。空 token 可查公开端点，搜索可能要求鉴权。令牌仅进入 HTTPS Authorization 头。自定义地址须可信。禁用自动重定向。401/403 直接失败。
- 默认超时 8 秒，单响应上限 4 MiB。网络异常、429、5xx 默认最多重试 2 次（MusicBrainz 客户端默认 3 次，退避 `2s → 4s → 8s`），指数退避。429 支持 Retry-After 秒数或 HTTP 日期，同源请求共享冷却期。调用方用 context 控制总时长。
- 沿用 `MUSICLIB_LOOKUP_CACHE_DIR` 与原子文件缓存，按来源和请求 URL 隔离。默认 MusicBrainz 7 天，Discogs 最长 6 小时。校验来源、时间和摘要，过期不复用。缓存写失败不影响本次有效响应。缓存有效期只控制读取，过期文件不会自动清理。
- `Options.Offline` 只读新鲜缓存。缺页、无网络、错误响应或重试耗尽返回可用 `errors.Is` 识别的 `ErrOfflineOrUnavailable`，由应用映射为 `LOOKUP_OFFLINE`。不会以部分全集或空候选冒充成功。参数错误单独返回。
- tidy 既有 `AlbumProvider.LookupAlbum`、结果类型、缓存键不变。Apple 仅在 not_found 时回退 MusicBrainz，不引入 Discogs 自动调用。

## 边界与验收

B3 可以展示缺口与来源，B6 可以提交条码或目录号。候选的选择、人工确认和未来的 source_metadata 挂载均交给上层。待决定的项目包括长期证据保留与清理、展示归属和刷新、令牌配置、多进程调度、罕见介质与特殊目录编号。接入前复核来源条款，尤其是图片及有时效限制的数据。

- 运行 `make check`、`make build-linux` 及 `go test -race ./internal/adapters/lookup`。保留架构测试，不修改内核和依赖。
- 用 Go 1.27 的 `httptest.NewTestServer` 内存网络和合成 JSON 覆盖跨页、多作品、多版次、错误、取消、缓存与离线。用虚拟时间验证共享间隔和 429 退避。测试不接触真实收藏或外网。

参考 [MusicBrainz API](https://musicbrainz.org/doc/MusicBrainz_API)、[关系与目录编号示例](https://musicbrainz.org/doc/MusicBrainz_API/Examples)、[Discogs API](https://www.discogs.com/developers/)、[发行市场定义](https://support.discogs.com/hc/en-us/articles/360005006754-Database-Guidelines-7-Country)、[API 条款](https://support.discogs.com/hc/en-us/articles/360009334593-API-Terms-of-Use)。
