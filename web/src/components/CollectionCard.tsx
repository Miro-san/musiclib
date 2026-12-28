import { CoverImage } from "./CoverImage";
import { CopyView } from "../types/collection";

/**
 * 63:88 收藏卡（design.md §4：版本是骨架，题签是署名）
 *
 * - 古典（classical）：现代录音档案材质（冷灰、墨黑、清晰目录排版），
 *   阅读顺序：作曲家 → 作品与目录号 → 独奏/指挥与乐团 → 辨版线索
 * - 流行/爵士（popular）：夜间唱片店橱窗材质（深暖炭底、封面主导），
 *   阅读顺序：专辑 → 艺人 → 辨版线索 → 厂牌/年份
 * - 硬红线：完整方封面不压规格徽章；不把品相 NM/VG+ 或事件印章变成主角；
 *   题签可选，未写则留白；待确认版次绝不补写未证实信息。
 */
export function CollectionCard({
  view,
  side = "front",
  selected = false,
  onClick,
  priority = false,
}: {
  view: CopyView;
  side?: "front" | "back";
  selected?: boolean;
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

  const editionLine = isPending
    ? "待确认版次"
    : release.editionCue ?? `${release.label} · ${release.releaseYear}`;

  const primaryTitle = isClassical
    ? work.classical!.workTitle
    : work.title;

  const secondaryName = isClassical
    ? work.classical!.composer
    : work.artist;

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
                {release.label} · {release.catalogNo}
              </dd>
            </div>
            <div className="min-w-0">
              <dt className="text-[11px]" style={{ color: mutedColor }}>
                版本说明
              </dt>
              <dd className="mt-0.5 break-words" style={{ color: secondaryColor }}>
                {isPending
                  ? "待确认版次（尚缺外部目录证据）"
                  : release.editionDetail ?? editionLine}
              </dd>
            </div>
            <div className="min-w-0">
              <dt className="text-[11px]" style={{ color: mutedColor }}>
                来历与存放
              </dt>
              <dd className="mt-0.5 break-words" style={{ color: secondaryColor }}>
                {copy.acquiredAt} · {copy.source}
                {copy.location
                  ? ` · ${copy.location.shelf} #${copy.location.slot}`
                  : " · 独立数字档案"}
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
      <div className="flex h-full flex-col p-2.5 text-left sm:p-3.5">
        {/* 顶行：统一编号位置 + 复本或形态轻量标识 */}
        <div
          className="mb-2.5 flex items-center justify-between gap-2 font-mono text-[11px] leading-none"
          style={{ color: mutedColor }}
        >
          <span translate="no">{copy.inventoryNo}</span>
          <span className="truncate">
            {duplicateCount > 1
              ? `同版复本 ${duplicateIndex}/${duplicateCount}`
              : isDigital
              ? "独立数字"
              : release.format}
          </span>
        </div>

        {/* 完整方封面：居中、四周留呼吸边距、绝不压盖角标 */}
        <div className="w-full shrink-0">
          <CoverImage
            coverUrl={release.coverUrl}
            title={primaryTitle}
            subtitle={secondaryName}
            priority={priority}
          />
        </div>

        {/* 主阅读区：古典与流行按各自阅读习惯分层 */}
        <div className="mt-3 flex flex-1 flex-col justify-between gap-2 min-w-0">
          <div className="min-w-0">
            {isClassical ? (
              <>
                <p
                  className="text-[11px] font-medium tracking-wide truncate"
                  style={{ color: secondaryColor }}
                >
                  {work.classical!.composer}
                </p>
                <h3 className="mt-0.5 font-serif text-[14px] font-medium leading-snug line-clamp-2 break-words">
                  {work.classical!.workTitle}
                  {work.classical!.catalogueNo && (
                    <span
                      className="ml-1.5 font-mono text-[11px] font-normal"
                      style={{ color: secondaryColor }}
                    >
                      {work.classical!.catalogueNo}
                    </span>
                  )}
                </h3>
                <p
                  className="mt-0.5 text-[11px] truncate"
                  style={{ color: mutedColor }}
                >
                  {work.classical!.performer}
                </p>
              </>
            ) : (
              <>
                <h3 className="font-serif text-[15px] font-medium leading-snug line-clamp-2 break-words">
                  {work.title}
                </h3>
                <p
                  className="mt-0.5 text-xs truncate"
                  style={{ color: secondaryColor }}
                >
                  {work.artist}
                </p>
              </>
            )}

            {/* 单条已确认辨版线索（骨架） */}
            <p
              className="mt-2 border-t pt-2 font-mono text-[11px] leading-snug line-clamp-2 break-words"
              style={{
                borderColor: dividerColor,
                color: isPending ? mutedColor : secondaryColor,
              }}
            >
              {editionLine}
            </p>
          </div>

          {/* 题签（署名）：可选，没写就留白 */}
          {copy.inscription && (
            <p
              className="font-serif text-[11px] leading-relaxed line-clamp-2 break-words"
              style={{ color: mutedColor }}
            >
              “{copy.inscription}”
            </p>
          )}
        </div>
      </div>
    );

  const baseClass = `block w-full sm:aspect-[63/88] rounded-[12px] border transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus-ring)] focus-visible:ring-offset-2 focus-visible:ring-offset-[var(--paper)] ${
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
