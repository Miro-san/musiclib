import { useEffect, useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { ChevronDown, ChevronLeft, ChevronUp, Pin } from "lucide-react";
import { collectionApi } from "../api/collectionApi";
import { CoverImage } from "../components/CoverImage";
import type {
  BackupStatus,
  CopyDetail,
  DatasetMode,
  DataSourceMode,
  DigitizationStatus,
  StorageIndependence,
  TraceSource,
} from "../types/collection";

const TRACE_SOURCE_LABEL: Record<TraceSource, string> = {
  user_note: "用户记录",
  system_fact: "系统事实",
  pending_import: "待确认",
};

const DIGITIZATION_LABEL: Record<DigitizationStatus, string> = {
  not_recorded: "未登记文件（≠ 未抓轨）",
  digitized: "已登记数字化文件",
  archived: "已归档",
};

const BACKUP_LABEL: Record<BackupStatus, string> = {
  no_files: "无已登记文件",
  single_copy_only: "仅单份拷贝（未备份）",
  backed_up_unverified: "有备份待验证",
  verified_backed_up: "已双位置验证备份",
  attention_required: "校验失败需处理",
};

const INDEPENDENCE_LABEL: Record<StorageIndependence, string> = {
  unknown: "未知",
  same_physical_alias: "同一物理别名（不可信）",
  same_filesystem_device: "同一文件系统设备（未物理隔离）",
  distinct_device_unconfirmed: "不同设备号（存储池独立性待人工确认）",
};

function formatCopyLocation(loc?: { shelf: string; slot?: number }, isDigital?: boolean): string {
  if (loc) {
    return loc.slot !== undefined ? `${loc.shelf} #${loc.slot}` : loc.shelf;
  }
  return isDigital ? "独立数字藏品（无物理柜位）" : "未分配柜位";
}

/**
 * 藏品册页（P0 只读验证版 / B3-P1 真实账本绑定）：
 * 完整方封面 + 古典/流行自适应标题 + 编号与存放位置 + 个人题签/手记
 * + 来历与版次证据 + 同版复本 + B2 诚实数字衍生与备份状态 + 默认折叠曲目表
 */
export function CopyDetailPage({
  mode,
  dataSource,
}: {
  mode: DatasetMode;
  dataSource: DataSourceMode;
}) {
  const { id } = useParams<{ id: string }>();
  const navigate = useNavigate();

  const [detail, setDetail] = useState<CopyDetail | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState("");
  const [tracksOpen, setTracksOpen] = useState(false);
  const [pinnedNotice, setPinnedNotice] = useState("");

  useEffect(() => {
    if (!id) return;
    let cancelled = false;
    setLoading(true);
    setLoadError("");
    setTracksOpen(false);
    setPinnedNotice("");
    collectionApi
      .getCopy(id, mode)
      .then((res) => {
        if (!cancelled) {
          setDetail(res);
          setLoading(false);
        }
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setLoadError(err instanceof Error ? err.message : "读取藏品详情失败");
          setLoading(false);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [id, mode, dataSource]);

  const handleGoBack = () => {
    if (window.history.length > 1) navigate(-1);
    else navigate("/");
  };

  const handlePinToDesk = async () => {
    if (!detail) return;
    await collectionApi.pinDeskCopy(detail.copy.id);
    setPinnedNotice("已放到案头（仅当前会话）。");
  };

  if (loading) {
    return (
      <div className="py-12 font-serif text-sm text-[var(--ink-muted)]">
        正在打开藏品册页…
      </div>
    );
  }

  if (loadError) {
    return (
      <div className="py-12 space-y-3">
        <p className="font-serif text-base text-[var(--ink)]">{loadError}</p>
        <button
          type="button"
          onClick={handleGoBack}
          className="text-xs text-[var(--ink)] underline underline-offset-4"
        >
          返回上一页
        </button>
      </div>
    );
  }

  if (!detail) {
    return (
      <div className="py-12 space-y-3">
        <p className="font-serif text-base text-[var(--ink)]">
          未找到这张藏品的记录。
        </p>
        <button
          type="button"
          onClick={handleGoBack}
          className="text-xs text-[var(--ink)] underline underline-offset-4"
        >
          返回上一页
        </button>
      </div>
    );
  }

  const { copy, release, work, siblingCopies, otherReleases, traces } = detail;
  const isClassical = work.repertoire === "classical" && Boolean(work.classical);
  const isPending = release.status === "pending_confirmation";
  const isDigital = copy.kind === "digital";
  const assetStatus = copy.assetStatus;
  const yearCountryText = [
    release.releaseYear !== undefined ? String(release.releaseYear) : "",
    release.country,
  ]
    .filter(Boolean)
    .join(" · ");

  return (
    <div className="space-y-8">
      <div className="flex items-center justify-between gap-4">
        <button
          type="button"
          onClick={handleGoBack}
          className="inline-flex items-center gap-1 text-xs text-[var(--ink-secondary)] hover:text-[var(--ink)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus-ring)]"
        >
          <ChevronLeft className="h-3.5 w-3.5" aria-hidden="true" />
          <span>返回</span>
        </button>

        <div className="flex items-center gap-3 text-xs">
          {pinnedNotice && (
            <span aria-live="polite" className="text-[var(--ink-muted)]">
              {pinnedNotice}
            </span>
          )}
          <button
            type="button"
            onClick={handlePinToDesk}
            className="inline-flex items-center gap-1 border border-[var(--hairline-strong)] px-2.5 py-1 text-xs text-[var(--ink)] hover:border-[var(--ink)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus-ring)]"
          >
            <Pin className="h-3 w-3" aria-hidden="true" />
            <span>放到案头</span>
          </button>
        </div>
      </div>

      <div className="grid grid-cols-1 gap-10 lg:grid-cols-12 items-start">
        {/* 左栏：完整方封面 */}
        <div className="lg:col-span-5 lg:sticky lg:top-20">
          <div className="border border-[var(--hairline)]">
            <CoverImage
              coverUrl={release.coverUrl}
              title={isClassical ? work.classical!.workTitle : work.title}
              subtitle={isClassical ? work.classical!.composer : work.artist}
              priority
            />
          </div>
          <div className="mt-2.5 flex items-center justify-between font-mono text-[11px] text-[var(--ink-muted)]">
            <span translate="no">{copy.inventoryNo}</span>
            <span>{formatCopyLocation(copy.location, isDigital)}</span>
          </div>
        </div>

        {/* 右栏：册页档案 */}
        <div className="lg:col-span-7 min-w-0 space-y-8">
          {/* 标题区（古典/流行自适应） */}
          <header className="space-y-1.5">
            {isClassical && (
              <p className="text-xs font-medium tracking-wide text-[var(--ink-secondary)]">
                {work.classical!.composer}
              </p>
            )}
            <h1 className="font-serif text-2xl sm:text-3xl font-medium leading-tight text-[var(--ink)] break-words">
              {isClassical ? work.classical!.workTitle : work.title}
              {isClassical && work.classical!.catalogueNo && (
                <span className="ml-2 font-mono text-base font-normal text-[var(--ink-secondary)]">
                  {work.classical!.catalogueNo}
                </span>
              )}
            </h1>
            <p className="text-sm text-[var(--ink-secondary)] break-words">
              {isClassical
                ? `${work.classical!.performer}${
                    work.classical!.recordingYear
                      ? ` · ${work.classical!.recordingYear} 年录音`
                      : ""
                  }`
                : [
                    work.artist,
                    work.year !== undefined ? String(work.year) : "",
                  ]
                    .filter(Boolean)
                    .join(" · ") || "艺人未记录"}
            </p>
          </header>

          {/* 题签与手记 */}
          {(copy.inscription || copy.note) && (
            <section className="space-y-2 border-t border-[var(--hairline)] pt-6">
              <h2 className="font-serif text-base font-medium text-[var(--ink)]">
                题签与手记
              </h2>
              {copy.inscription && (
                <p className="font-serif text-sm leading-relaxed text-[var(--ink)] break-words">
                  “{copy.inscription}”
                </p>
              )}
              {copy.note && (
                <p className="text-sm leading-relaxed text-[var(--ink-secondary)] break-words">
                  {copy.note}
                </p>
              )}
            </section>
          )}

          {/* 来历与版次证据 */}
          <section className="space-y-4 border-t border-[var(--hairline)] pt-6">
            <div className="flex items-baseline justify-between gap-2">
              <h2 className="font-serif text-base font-medium text-[var(--ink)]">
                来历与版次证据
              </h2>
              <span className="font-mono text-xs text-[var(--ink-muted)]">
                {isPending ? "待确认版次" : "已确认版次"}
              </span>
            </div>

            <dl className="grid grid-cols-2 gap-x-6 gap-y-3 text-sm sm:grid-cols-3">
              <div className="min-w-0">
                <dt className="text-xs text-[var(--ink-muted)]">形态</dt>
                <dd className="mt-0.5 font-mono text-[var(--ink)]">
                  {isDigital ? "独立数字" : release.format || "实体"}
                </dd>
              </div>
              <div className="min-w-0">
                <dt className="text-xs text-[var(--ink-muted)]">厂牌</dt>
                <dd className="mt-0.5 text-[var(--ink)] break-words">
                  {release.label || "—"}
                </dd>
              </div>
              <div className="min-w-0">
                <dt className="text-xs text-[var(--ink-muted)]">目录号</dt>
                <dd className="mt-0.5 font-mono text-[var(--ink)] break-all">
                  {release.catalogNo || "—"}
                </dd>
              </div>
              {release.barcode && (
                <div className="min-w-0">
                  <dt className="text-xs text-[var(--ink-muted)]">条码</dt>
                  <dd className="mt-0.5 font-mono text-[var(--ink)] break-all">
                    {release.barcode}
                  </dd>
                </div>
              )}
              <div className="min-w-0">
                <dt className="text-xs text-[var(--ink-muted)]">发行年份</dt>
                <dd className="mt-0.5 font-mono text-[var(--ink)]">
                  {yearCountryText || "—"}
                </dd>
              </div>
              <div className="min-w-0">
                <dt className="text-xs text-[var(--ink-muted)]">入藏日期</dt>
                <dd className="mt-0.5 font-mono text-[var(--ink)]">
                  {copy.acquiredAt || "—"}
                </dd>
              </div>
              <div className="min-w-0">
                <dt className="text-xs text-[var(--ink-muted)]">来源</dt>
                <dd className="mt-0.5 text-[var(--ink)] break-words">
                  {copy.source || "—"}
                </dd>
              </div>
              {!isDigital && copy.condition && (
                <div className="min-w-0">
                  <dt className="text-xs text-[var(--ink-muted)]">
                    品相（盘面 / 封套）
                  </dt>
                  <dd className="mt-0.5 font-mono text-[var(--ink)]">
                    {copy.condition.media} / {copy.condition.sleeve}
                  </dd>
                </div>
              )}
              {!isDigital && !copy.condition && copy.conditionText && (
                <div className="min-w-0">
                  <dt className="text-xs text-[var(--ink-muted)]">品相</dt>
                  <dd className="mt-0.5 font-mono text-[var(--ink)] break-words">
                    {copy.conditionText}
                  </dd>
                </div>
              )}
            </dl>

            {release.editionDetail && (
              <p className="text-xs leading-relaxed text-[var(--ink-secondary)]">
                {release.editionDetail}
              </p>
            )}
          </section>

          {/* 同版复本与同作品其他版本 */}
          {(siblingCopies.length > 0 || otherReleases.length > 0) && (
            <section className="space-y-3 border-t border-[var(--hairline)] pt-6 text-xs">
              <h2 className="font-serif text-base font-medium text-[var(--ink)]">
                同版复本与其他版本
              </h2>

              {siblingCopies.length > 0 && (
                <div className="space-y-1">
                  <p className="text-[var(--ink-muted)]">同版复本</p>
                  <div className="flex flex-wrap gap-3">
                    {siblingCopies.map((sib) => (
                      <Link
                        key={sib.id}
                        to={`/copy/${sib.id}`}
                        className="font-mono text-[var(--ink)] underline underline-offset-4 hover:opacity-75"
                      >
                        {sib.inventoryNo}（
                        {formatCopyLocation(sib.location, sib.kind === "digital")}
                        ）
                      </Link>
                    ))}
                  </div>
                </div>
              )}

              {otherReleases.length > 0 && (
                <div className="space-y-1 pt-1">
                  <p className="text-[var(--ink-muted)]">同一作品的其他录音与版本</p>
                  <ul className="divide-y divide-[var(--hairline)]">
                    {otherReleases.map(({ release: rel, ownedCopies }) => (
                      <li
                        key={rel.id}
                        className="flex items-center justify-between gap-3 py-2"
                      >
                        <span className="min-w-0 break-words text-[var(--ink-secondary)]">
                          <span className="font-mono">{rel.format || "版本"}</span> ·{" "}
                          {rel.editionCue ??
                            ([rel.label, rel.catalogNo].filter(Boolean).join(" ") ||
                              work.title)}
                        </span>
                        <div className="flex shrink-0 flex-col gap-2">
                          {ownedCopies.map((owned) => (
                            <Link
                              key={owned.id}
                              to={`/copy/${owned.id}`}
                              className="font-mono text-[var(--ink)] underline underline-offset-4 hover:opacity-75"
                            >
                              {owned.inventoryNo}
                            </Link>
                          ))}
                        </div>
                      </li>
                    ))}
                  </ul>
                </div>
              )}
            </section>
          )}

          {/* 数字化衍生状态（语气平静，不用警告色；真实账本诚实透出 B2 细分状态） */}
          <section className="space-y-3 border-t border-[var(--hairline)] pt-6">
            <h2 className="font-serif text-base font-medium text-[var(--ink)]">
              数字衍生与维护
            </h2>
            {assetStatus ? (
              <div className="space-y-4">
                <dl className="grid grid-cols-2 gap-x-6 gap-y-4 text-xs sm:grid-cols-3">
                  <div className="min-w-0">
                    <dt className="text-[var(--ink-muted)]">
                      数字化状态（digitization_status）
                    </dt>
                    <dd className="mt-1 text-[var(--ink)] break-words">
                      {DIGITIZATION_LABEL[assetStatus.digitizationStatus]}
                      <span className="block font-mono text-[10px] text-[var(--ink-muted)]">
                        {assetStatus.digitizationStatus}
                      </span>
                    </dd>
                  </div>
                  <div className="min-w-0">
                    <dt className="text-[var(--ink-muted)]">
                      备份状态（backup_status）
                    </dt>
                    <dd className="mt-1 text-[var(--ink)] break-words">
                      {BACKUP_LABEL[assetStatus.backupStatus]}
                      <span className="block font-mono text-[10px] text-[var(--ink-muted)]">
                        {assetStatus.backupStatus}
                      </span>
                    </dd>
                  </div>
                  <div className="min-w-0">
                    <dt className="text-[var(--ink-muted)]">
                      文件一致性（consistency_verified）
                    </dt>
                    <dd className="mt-1 text-[var(--ink)]">
                      {assetStatus.consistencyVerified ? "已核验" : "未完成"}
                      <span className="block font-mono text-[10px] text-[var(--ink-muted)]">
                        {String(assetStatus.consistencyVerified)}
                      </span>
                    </dd>
                  </div>
                  <div className="min-w-0">
                    <dt className="text-[var(--ink-muted)]">
                      存储独立性（storage_independence）
                    </dt>
                    <dd className="mt-1 text-[var(--ink)] break-words">
                      {INDEPENDENCE_LABEL[assetStatus.storageIndependence]}
                      <span className="block font-mono text-[10px] text-[var(--ink-muted)]">
                        {assetStatus.storageIndependence}
                      </span>
                    </dd>
                  </div>
                  <div className="min-w-0">
                    <dt className="text-[var(--ink-muted)]">
                      上次验证时间（last_verified_at）
                    </dt>
                    <dd className="mt-1 font-mono text-[var(--ink)] break-all">
                      {assetStatus.lastVerifiedAt ?? "未验证"}
                    </dd>
                  </div>
                  <div className="min-w-0">
                    <dt className="text-[var(--ink-muted)]">
                      可播状态（playable）
                    </dt>
                    <dd className="mt-1 text-[var(--ink)]">
                      {assetStatus.playable ? "存在未失败主拷贝音频" : "不可播"}
                      <span className="block font-mono text-[10px] text-[var(--ink-muted)]">
                        {String(assetStatus.playable)}
                      </span>
                    </dd>
                  </div>
                </dl>

                {assetStatus.fileSets.length > 0 && (
                  <div className="space-y-1.5 border-t border-[var(--hairline)] pt-3 text-xs">
                    <p className="text-[var(--ink-muted)]">
                      已登记文件集（{assetStatus.fileSets.length}）
                    </p>
                    <ul className="divide-y divide-[var(--hairline)]">
                      {assetStatus.fileSets.map((fs) => (
                        <li
                          key={fs.fileSetId}
                          className="py-2 flex flex-wrap items-baseline justify-between gap-2"
                        >
                          <div className="min-w-0">
                            <span className="font-medium text-[var(--ink)]">
                              {fs.locationName}
                            </span>
                            <span className="mx-1.5 text-[var(--ink-muted)]">·</span>
                            <span className="font-mono text-[11px] text-[var(--ink-secondary)]">
                              {fs.role}
                            </span>
                            <span className="block font-mono text-[11px] text-[var(--ink-muted)] break-all">
                              {fs.relDir}
                            </span>
                          </div>
                          <span className="shrink-0 font-mono text-[11px] text-[var(--ink-secondary)]">
                            {fs.verifyStatus} · 音频 {fs.audioFiles}
                          </span>
                        </li>
                      ))}
                    </ul>
                  </div>
                )}
              </div>
            ) : (
              <dl className="grid grid-cols-2 gap-4 text-xs sm:grid-cols-3">
                <div>
                  <dt className="text-[var(--ink-muted)]">
                    {isDigital ? "资产规格" : "抓轨状态"}
                  </dt>
                  <dd className="mt-1 font-mono text-[var(--ink)]">
                    {isDigital
                      ? copy.digital?.codec ?? "已登记数字原档"
                      : copy.digital?.ripped
                      ? `已抓轨 · ${copy.digital.codec ?? "FLAC"}`
                      : "待抓轨"}
                  </dd>
                </div>
                <div>
                  <dt className="text-[var(--ink-muted)]">备份状态</dt>
                  <dd className="mt-1 text-[var(--ink)]">
                    {copy.digital?.backedUp ? "已备份" : "待备份"}
                  </dd>
                </div>
                <div>
                  <dt className="text-[var(--ink-muted)]">备份位置</dt>
                  <dd className="mt-1 text-[var(--ink-secondary)]">
                    {copy.digital?.backupTarget ?? "—"}
                  </dd>
                </div>
              </dl>
            )}
          </section>

          {/* 时间痕迹（带明确来源标注） */}
          {traces.length > 0 && (
            <section className="space-y-3 border-t border-[var(--hairline)] pt-6">
              <h2 className="font-serif text-base font-medium text-[var(--ink)]">
                时间痕迹
              </h2>
              <ul className="divide-y divide-[var(--hairline)] text-xs">
                {traces.map((tr) => (
                  <li key={tr.id} className="py-2.5 flex items-baseline justify-between gap-4">
                    <div className="min-w-0">
                      <p className="text-[var(--ink)] break-words">{tr.summary}</p>
                      <p className="mt-0.5 font-mono text-[10px] text-[var(--ink-muted)]">
                        来源：{TRACE_SOURCE_LABEL[tr.source]}
                      </p>
                    </div>
                    <span className="shrink-0 font-mono text-[11px] text-[var(--ink-muted)]">
                      {tr.date}
                    </span>
                  </li>
                ))}
              </ul>
            </section>
          )}

          {/* 曲目（默认折叠，位于最下方） */}
          {work.tracks && work.tracks.length > 0 && (
            <section className="border-t border-[var(--hairline)] pt-6">
              <button
                type="button"
                onClick={() => setTracksOpen((o) => !o)}
                aria-expanded={tracksOpen}
                className="flex w-full items-center justify-between text-left focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus-ring)]"
              >
                <h2 className="font-serif text-base font-medium text-[var(--ink)]">
                  曲目
                  <span className="ml-2 font-mono text-xs font-normal text-[var(--ink-muted)]">
                    {work.tracks.length} 首
                  </span>
                </h2>
                {tracksOpen ? (
                  <ChevronUp
                    className="h-4 w-4 text-[var(--ink-muted)]"
                    aria-hidden="true"
                  />
                ) : (
                  <ChevronDown
                    className="h-4 w-4 text-[var(--ink-muted)]"
                    aria-hidden="true"
                  />
                )}
              </button>

              {tracksOpen && (
                <ol className="mt-4 divide-y divide-[var(--hairline)] text-sm">
                  {work.tracks.map((tr) => (
                    <li
                      key={tr.no}
                      className="flex items-baseline justify-between gap-4 py-2"
                    >
                      <div className="flex items-baseline gap-3 min-w-0">
                        <span className="w-5 shrink-0 font-mono text-xs text-[var(--ink-muted)]">
                          {String(tr.no).padStart(2, "0")}
                        </span>
                        <span className="font-serif text-[var(--ink)] break-words">
                          {tr.title}
                        </span>
                      </div>
                      <span className="shrink-0 font-mono text-xs text-[var(--ink-muted)]">
                        {tr.duration}
                      </span>
                    </li>
                  ))}
                </ol>
              )}
            </section>
          )}
        </div>
      </div>
    </div>
  );
}
