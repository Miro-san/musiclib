import { CoverImage } from "./CoverImage";
import { CopyView } from "../types/collection";

/**
 * 63:88 收藏卡（design.md §4：版本是骨架，题签是署名）
 *
 * - 桌面 3 列 / 单卡放大保持 63:88 比例；手机 2 列网格自适应高度并在小卡上收起题签，避免 390px 爆框
 * - 浅色主题下古典（冷灰档案纸）与流行/爵士（暖米白封套纸）同属纸面色阶；深色主题下流行卡呈现夜间橱窗质感
 * - 硬红线：完整方封面不压规格徽章；不把品相 NM/VG+ 或事件印章变成主角；待确认版次绝不补写未证实信息
 */
export function CollectionCard({
  view,
  side = "front",
  selected = false,
  compact = false,
  onClick,
  priority = false,
}: {
  view: CopyView;
  side?: "front" | "back";
  selected?: boolean;
  /** 在手机 2 列网格中启用紧凑适配，防止 63:88 固定高度溢出 */
  compact?: boolean;
  onClick?: () => void;
  priority?: boolean;
}) {
  const { copy, release, work, duplicateCount, duplicateIndex } = view;
  const isClassical = work.repertoire === "classical" && Boolean(work.classical);
  const isPending = release.status === "pending_confirmation";
  const isDigital = copy.kind === "digital";

  const surfaceStyle = isClassical
    ? {
        backgroundColor: "var(--classical-bg)",
        borderColor: selected ? "var(--ink)" : "var(--classical-border)",
        color: "var(--classical-ink)",
      }
    : {
        backgroundColor: "var(--popular-bg)",
        borderColor: selected ? "var(--ink)" : "var(--popular-border)",
        color: "var(--popular-ink)",
      };

  const secondaryColor = isClassical
    ? "var(--classical-secondary)"
    : "var(--popular-secondary)";
  const mutedColor = isClassical
    ? "var(--classical-muted)"
    : "var(--popular-muted)";
  const dividerColor = isClassical
    ? "var(--classical-border)"
    : "var(--popular-border)";

  const baseEdition = isPending
    ? "待确认版次"
    : release.editionCue ??
      ([
        release.label,
        release.releaseYear !== undefined ? String(release.releaseYear) : "",
      ]
        .filter(Boolean)
        .join(" · ") || "已确认版次");

  const editionLine =
    duplicateCount > 1 && copy.copyCue
      ? `${baseEdition} · ${copy.copyCue}`
      : baseEdition;

  const primaryTitle = isClassical ? work.classical!.workTitle : work.title;
  const secondaryName = isClassical ? work.classical!.composer : work.artist;

  const labelCatalogText =
    [release.label, release.catalogNo].filter(Boolean).join(" · ") || "未记录";
  const provenanceLocationText = [
    copy.acquiredAt,
    copy.source,
    copy.location
      ? copy.location.slot !== undefined
        ? `${copy.location.shelf} #${copy.location.slot}`
        : copy.location.shelf
      : isDigital
      ? "独立数字档案"
      : "未分配柜位",
  ]
    .filter(Boolean)
    .join(" · ");

  const content =
    side === "back" ? (
      <div className="flex h-full flex-col justify-between p-4 text-left">
        <div className="space-y-3 min-w-0">
          <div
            className="flex items-center justify-between gap-2 border-b pb-2 font-mono text-[11px]"
            style={{ borderColor: dividerColor, color: mutedColor }}
          >
            <span translate="no">{copy.inventoryNo}</span>
            <span>{isDigital ? "独立数字藏品" : "实体藏品"}</span>
          </div>

          <div className="min-w-0">
            <div className="font-serif text-sm font-medium leading-snug break-words">
              {primaryTitle}
            </div>
            <div
              className="mt-0.5 text-xs break-words"
              style={{ color: secondaryColor }}
            >
              {isClassical ? work.classical!.performer : work.artist}
            </div>
          </div>

          <dl className="space-y-2 pt-1 text-xs">
            <div className="min-w-0">
              <dt className="text-[11px]" style={{ color: mutedColor }}>
                厂牌与目录号
              </dt>
              <dd className="mt-0.5 font-mono break-all">
                {labelCatalogText}
              </dd>
            </div>
            <div className="min-w-0">
              <dt className="text-[11px]" style={{ color: mutedColor }}>
                版本说明
              </dt>
              <dd className="mt-0.5 break-words" style={{ color: secondaryColor }}>
                {isPending
                  ? "待确认版次（尚缺外部目录证据）"
                  : release.editionDetail ?? baseEdition}
              </dd>
            </div>
            <div className="min-w-0">
              <dt className="text-[11px]" style={{ color: mutedColor }}>
                来历与存放
              </dt>
              <dd className="mt-0.5 break-words" style={{ color: secondaryColor }}>
                {provenanceLocationText}
              </dd>
            </div>
          </dl>
        </div>

        <div
          className="border-t pt-3 min-w-0"
          style={{ borderColor: dividerColor }}
        >
          {copy.inscription ? (
            <p className="font-serif text-xs leading-relaxed break-words">
              “{copy.inscription}”
            </p>
          ) : (
            <p className="text-[11px]" style={{ color: mutedColor }}>
              未留本人题签
            </p>
          )}
        </div>
      </div>
    ) : (
      <div
        className={`flex h-full flex-col text-left ${
          compact ? "p-2.5 sm:p-3.5" : "p-3.5"
        }`}
      >
        {/* 顶行：统一编号位置 + 复本或形态轻量标识 */}
        <div
          className="mb-2 flex items-center justify-between gap-1.5 font-mono text-[10px] sm:text-[11px] leading-none"
          style={{ color: mutedColor }}
        >
          <span translate="no">{copy.inventoryNo}</span>
          <span className="truncate">
            {duplicateCount > 1
              ? `复本 ${duplicateIndex}/${duplicateCount}`
              : isDigital
              ? "独立数字"
              : release.format || "实体"}
          </span>
        </div>

        {/* 完整方封面：居中、绝不压盖角标 */}
        <div className="w-full shrink-0">
          <CoverImage
            coverUrl={release.coverUrl}
            title={primaryTitle}
            subtitle={secondaryName}
            priority={priority}
          />
        </div>

        {/* 主阅读区：古典与流行按各自阅读习惯分层 */}
        <div className="mt-2.5 sm:mt-3 flex flex-1 flex-col justify-between gap-2 min-w-0">
          <div className="min-w-0">
            {isClassical ? (
              <>
                <p
                  className="text-[10px] sm:text-[11px] font-medium tracking-wide truncate"
                  style={{ color: secondaryColor }}
                >
                  {work.classical!.composer}
                </p>
                <h3 className="mt-0.5 font-serif text-[13px] sm:text-[14px] font-medium leading-snug line-clamp-2 break-words">
                  {work.classical!.workTitle}
                  {work.classical!.catalogueNo && (
                    <span
                      className="ml-1 font-mono text-[10px] sm:text-[11px] font-normal"
                      style={{ color: secondaryColor }}
                    >
                      {work.classical!.catalogueNo}
                    </span>
                  )}
                </h3>
                <p
                  className="mt-0.5 text-[10px] sm:text-[11px] truncate"
                  style={{ color: mutedColor }}
                >
                  {work.classical!.performer}
                </p>
              </>
            ) : (
              <>
                <h3 className="font-serif text-[14px] sm:text-[15px] font-medium leading-snug line-clamp-2 break-words">
                  {work.title}
                </h3>
                <p
                  className="mt-0.5 text-[11px] sm:text-xs truncate"
                  style={{ color: secondaryColor }}
                >
                  {work.artist}
                </p>
              </>
            )}

            {/* 单条已确认辨版线索（骨架） */}
            <p
              className="mt-2 border-t pt-1.5 sm:pt-2 font-mono text-[10px] sm:text-[11px] leading-snug line-clamp-2 break-words"
              style={{
                borderColor: dividerColor,
                color: isPending ? mutedColor : secondaryColor,
              }}
            >
              {editionLine}
            </p>
          </div>

          {/* 题签（署名）：桌面与单卡展示，手机 2 列紧凑卡收起以防 390px 溢出 */}
          {copy.inscription && (
            <p
              className={`font-serif text-[11px] leading-relaxed line-clamp-2 break-words ${
                compact ? "hidden sm:block" : "block"
              }`}
              style={{ color: mutedColor }}
            >
              “{copy.inscription}”
            </p>
          )}
        </div>
      </div>
    );

  const aspectClass = compact ? "sm:aspect-[63/88]" : "aspect-[63/88]";
  const baseClass = `block w-full ${aspectClass} rounded-[12px] border transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus-ring)] focus-visible:ring-offset-2 focus-visible:ring-offset-[var(--paper)] ${
    selected ? "ring-1 ring-[var(--ink)]" : ""
  }`;

  if (onClick) {
    return (
      <button
        type="button"
        onClick={onClick}
        style={surfaceStyle}
        className={`${baseClass} cursor-pointer`}
      >
        {content}
      </button>
    );
  }

  return (
    <article style={surfaceStyle} className={baseClass}>
      {content}
    </article>
  );
}
