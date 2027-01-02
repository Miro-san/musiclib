import type { ClassicalComposerWorksResponse } from "./api-types.ts";
import {
  formatCatalogue,
  formatEraLabel,
  formatLifeSpan,
  groupWorksByForm,
} from "./classicalModel.ts";

export interface ClassicalComposerViewProps {
  data: ClassicalComposerWorksResponse | null;
  isMock: boolean;
  onOpenWork: (workId: string, focusSelector: string) => void;
}

/**
 * P2 Composer page: groups works by work_form.
 * Never shows release_count or item_count (Contract §1.6).
 * Missing mock data renders a clean empty state preserving title & back button.
 */
export function ClassicalComposerView({
  data,
  isMock,
  onOpenWork,
}: ClassicalComposerViewProps) {
  if (!data) {
    return (
      <div className="ch-stage">
        <div className="ch-page-head">
          <div>
            <h1 className="ch-page-title">作曲家</h1>
          </div>
        </div>
        <div className="ch-empty-state">
          <div className="ch-empty-state-title">未找到该作曲家</div>
          <div>请点击左上角返回继续浏览古典馆。</div>
        </div>
      </div>
    );
  }

  const { composer, works } = data;
  const eraLabel = formatEraLabel(composer.era);
  const life = formatLifeSpan(composer.birth_year, composer.death_year);
  const totalRecordings = works.reduce((sum, w) => sum + w.recording_count, 0);
  const formGroups = groupWorksByForm(works);

  const composerName = composer.display_name || composer.canonical_name || "作曲家";
  return (
    <div className="ch-stage">
      <div className="ch-page-head">
        <div>
          <div className="ch-work-eyebrow">
            <span>{eraLabel}</span>
            {life && (
              <>
                <span>·</span>
                <span className="ch-mono">{life}</span>
              </>
            )}
          </div>
          <h1 className="ch-page-title">{composerName}</h1>
          <p className="ch-page-sub">
            {composer.canonical_name && composer.canonical_name !== composerName && (
              <span>{composer.canonical_name}</span>
            )}
            {isMock && <span className="ch-mock-tag">示意数据</span>}
          </p>
        </div>
        <div className="ch-page-meta-right">
          {works.length} 部作品 · {totalRecordings} 条录音
        </div>
      </div>

      {works.length === 0 ? (
        <div className="ch-empty-state">
          <div className="ch-empty-state-title">示意数据未录入</div>
          <div>该作曲家的作品明细尚未录入本轮示意数据，可点左上角返回继续浏览。</div>
        </div>
      ) : (
        formGroups.map((group) => (
          <section key={group.form} className="ch-genre-block">
            <div className="ch-genre-head">{group.label}</div>
            {group.works.map((w) => {
              const cat = formatCatalogue(w.catalogue_system, w.catalogue_number);
              const titleText = w.nickname ? `${w.title}「${w.nickname}」` : w.title;
              const selector = `[data-classical-work-id="${CSS.escape(w.work_id)}"]`;
              return (
                <button
                  key={w.work_id}
                  type="button"
                  data-classical-work-id={w.work_id}
                  className="ch-work-row"
                  onClick={() => onOpenWork(w.work_id, selector)}
                >
                  <span className="ch-work-row-left">
                    <span className="ch-work-row-title">{titleText}</span>
                    {cat && <span className="ch-work-row-cat">{cat}</span>}
                    {w.has_live && (
                      <span className="ch-badge ch-badge--live">Live</span>
                    )}
                    {w.has_excerpt_only && (
                      <span className="ch-badge ch-badge--excerpt">Excerpts</span>
                    )}
                  </span>
                  <span className="ch-composer-count">
                    {w.recording_count} 条录音 →
                  </span>
                </button>
              );
            })}
          </section>
        ))
      )}
    </div>
  );
}
