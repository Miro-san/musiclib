import type { ClassicalComposersResponse } from "./api-types.ts";
import {
  formatCatalogue,
  groupComposersByEra,
  shouldShowCurationStrip,
} from "./classicalModel.ts";

export interface ClassicalHomeViewProps {
  data: ClassicalComposersResponse;
  isMock: boolean;
  onOpenComposer: (artistId: string, focusSelector: string) => void;
  onOpenWork: (workId: string, focusSelector: string) => void;
}

/**
 * P1 Classical Hall landing view.
 *   - Single-row curation strip auto-hides when `curation_works.length < 2`.
 *   - Era-grouped composer directory.
 *   - Never shows release_count or item_count (Contract §1.6).
 */
export function ClassicalHomeView({
  data,
  isMock,
  onOpenComposer,
  onOpenWork,
}: ClassicalHomeViewProps) {
  const showCuration = shouldShowCurationStrip(data);
  const eraGroups = groupComposersByEra(data.composers);

  return (
    <div className="ch-stage">
      <div className="ch-page-head">
        <div>
          <h1 className="ch-page-title">古典馆</h1>
          <p className="ch-page-sub">
            <span>按作曲家与作品探索私人收藏</span>
            {isMock && <span className="ch-mock-tag">示意数据</span>}
          </p>
        </div>
        <div className="ch-page-meta-right">
          {data.summary.composer_count} 位作曲家 · {data.summary.work_count} 部作品 ·{" "}
          {data.summary.recording_count} 条录音
        </div>
      </div>

      {showCuration && (
        <section className="ch-curation-strip" aria-label="多演绎策展">
          <div className="ch-curation-label-row">
            <span className="ch-section-eyebrow">多演绎深藏 · 藏品切面</span>
            <span className="ch-mono" style={{ fontSize: 11, color: "var(--ch-ink-muted)" }}>
              仅披露作品与演绎层
            </span>
          </div>
          <div className="ch-curation-grid">
            {data.curation_works.map((w) => {
              const cat = formatCatalogue(w.catalogue_system, w.catalogue_number);
              const titleText = w.nickname ? `${w.title}「${w.nickname}」` : w.title;
              const selector = `[data-classical-curation-id="${CSS.escape(w.work_id)}"]`;
              const coverThumb =
                w.work_id === "w-bwv988" ? "/covers/goldberg1955.jpg" : null;
              return (
                <button
                  key={w.work_id}
                  type="button"
                  data-classical-curation-id={w.work_id}
                  className="ch-curation-card"
                  onClick={() => onOpenWork(w.work_id, selector)}
                >
                  {coverThumb ? (
                    <img
                      className="ch-curation-thumb"
                      src={coverThumb}
                      alt={w.title}
                      width={54}
                      height={54}
                    />
                  ) : (
                    <div className="ch-curation-thumb--empty" aria-hidden="true">
                      无图
                    </div>
                  )}
                  <div className="ch-curation-body">
                    <div className="ch-curation-kicker">
                      多演绎深藏 · {w.recording_count} 次录音
                    </div>
                    <div className="ch-curation-title">{titleText}</div>
                    <div className="ch-curation-meta">
                      {[w.composer_display_name, cat].filter(Boolean).join(" · ")}
                    </div>
                  </div>
                </button>
              );
            })}
          </div>
        </section>
      )}

      <section aria-label="作曲家目录">
        {eraGroups.length === 0 ? (
          <div className="ch-empty-state">
            <div className="ch-empty-state-title">暂无古典收藏</div>
            <div>当前账本尚无已收录的古典作曲家作品。</div>
          </div>
        ) : (
          <div className="ch-era-grid">
            {eraGroups.map((group) => (
              <div key={group.era}>
                <div className="ch-era-head">
                  <span className="ch-era-name">{group.label}</span>
                  {group.span && <span className="ch-era-span">{group.span}</span>}
                </div>
                {group.composers.map((c) => {
                  const selector = `[data-classical-composer-id="${CSS.escape(c.artist_id)}"]`;
                  const composerName = c.display_name || c.canonical_name || "作曲家";
                  return (
                    <button
                      key={c.artist_id}
                      type="button"
                      data-classical-composer-id={c.artist_id}
                      className="ch-composer-row"
                      onClick={() => onOpenComposer(c.artist_id, selector)}
                    >
                      <span className="ch-composer-name-wrap">
                        <span className="ch-composer-zh">{composerName}</span>
                        {c.canonical_name && c.canonical_name !== composerName && (
                          <span className="ch-composer-orig">{c.canonical_name}</span>
                        )}
                      </span>
                      <span className="ch-composer-count">
                        {c.work_count} 部作品 · {c.recording_count} 条录音
                      </span>
                    </button>
                  );
                })}
              </div>
            ))}
          </div>
        )}
      </section>
    </div>
  );
}
