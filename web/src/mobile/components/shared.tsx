import type { ApiPopAlbum, MobileTheme } from "../types";

export function ThemeToggleIcon({
  theme,
  onToggle,
}: {
  theme: MobileTheme;
  onToggle: () => void;
}) {
  return (
    <button
      type="button"
      className="ml-ghost-icon-btn"
      onClick={onToggle}
      aria-label="切换日夜模式"
      title={theme === "day" ? "切换夜间模式" : "切换日间模式"}
    >
      {theme === "day" ? (
        <svg
          width="17"
          height="17"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          strokeWidth="1.8"
          strokeLinecap="round"
        >
          <circle cx="12" cy="12" r="4.2" />
          <path d="M12 2.5v2M12 19.5v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2.5 12h2M19.5 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4" />
        </svg>
      ) : (
        <svg
          width="16"
          height="16"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          strokeWidth="1.8"
          strokeLinecap="round"
          strokeLinejoin="round"
        >
          <path d="M20.5 14.2A8.5 8.5 0 0 1 9.8 3.5a8.5 8.5 0 1 0 10.7 10.7z" />
        </svg>
      )}
    </button>
  );
}

export function HallArrowIcon() {
  return (
    <svg
      className="ml-hall-arrow"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.8"
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      <path d="M5 12h14" />
      <path d="M13 6l6 6-6 6" />
    </svg>
  );
}

export function AudioStatusDot({
  status,
  onToast,
}: {
  status: "verified" | "unverified" | "none" | undefined;
  onToast?: (msg: string) => void;
}) {
  if (!status || status === "none") return null;
  const label = status === "verified" ? "本地无损音源已核验" : "数字音源待核验";
  return (
    <span
      role="button"
      tabIndex={0}
      className={`ml-audio-dot ${status}`}
      title={label}
      aria-label={label}
      onClick={(e) => {
        e.stopPropagation();
        onToast?.(label);
      }}
      onKeyDown={(e) => {
        if (e.key === "Enter" || e.key === " ") {
          e.preventDefault();
          e.stopPropagation();
          onToast?.(label);
        }
      }}
    />
  );
}

export function formatAcquiredYM(raw: string | null | undefined): string {
  if (!raw) return "";
  const m = raw.trim().match(/^(\d{4})[-/.](\d{2})/);
  if (m) return `${m[1]}.${m[2]}`;
  return "";
}

export function getAlbumAcquiredRaw(album: ApiPopAlbum): string {
  let latest = "";
  for (const rel of album.releases) {
    for (const c of rel.copies) {
      const acq = c.item.acquired_on || c.item.created_at || "";
      if (acq && acq > latest) latest = acq;
    }
  }
  return latest;
}

export function getAlbumFormatSummary(album: ApiPopAlbum): string {
  const counts = new Map<string, number>();
  for (const rel of album.releases) {
    const rawFmt = (rel.release.format || "").trim();
    const copyLen = rel.copies.length > 0 ? rel.copies.length : 1;
    if (!rawFmt) continue;
    let bucket = rawFmt;
    if (/lp|vinyl|黑胶/i.test(rawFmt)) bucket = "Vinyl";
    else if (/sacd/i.test(rawFmt)) bucket = "SACD";
    else if (/cd/i.test(rawFmt)) bucket = "CD";
    else if (/digital|flac|dsd|hi-res|数字/i.test(rawFmt)) bucket = "Digital";
    counts.set(bucket, (counts.get(bucket) ?? 0) + copyLen);
  }
  if (counts.size === 0) {
    return album.copy_count > 1 ? `藏品 ×${album.copy_count}` : "";
  }
  const order = ["Vinyl", "CD", "SACD", "Digital"];
  const ordered = [
    ...order.filter((k) => counts.has(k)),
    ...[...counts.keys()].filter((k) => !order.includes(k)),
  ];
  return ordered
    .map((k) => {
      const n = counts.get(k) ?? 0;
      return n > 1 ? `${k} ×${n}` : k;
    })
    .join(" / ");
}

export function getAlbumDigitalStatus(album: ApiPopAlbum): "verified" | "unverified" | "none" {
  let hasFiles = false;
  for (const rel of album.releases) {
    for (const c of rel.copies) {
      const st = c.asset_status;
      if (st?.consistency_verified) return "verified";
      if ((st?.file_set_count ?? 0) > 0 || c.item.kind === "digital") {
        hasFiles = true;
      }
    }
  }
  return hasFiles ? "unverified" : "none";
}

export function getAlbumPrimaryLabel(album: ApiPopAlbum): string {
  return (album.releases[0]?.release.label || "").trim();
}

export function formatTrackDurationTotal(tracks: Array<{ duration?: string }>): string {
  let totalSec = 0;
  for (const t of tracks) {
    const m = String(t.duration || "").match(/^(\d+):(\d{2})$/);
    if (m) {
      totalSec += Number(m[1]) * 60 + Number(m[2]);
    }
  }
  if (totalSec <= 0) return `${tracks.length} 首`;
  const mins = Math.max(1, Math.round(totalSec / 60));
  return `${tracks.length} 首 · ${mins} 分钟`;
}

export function getArtistInitialChar(name: string): string {
  const ch = (name || "#").trim()[0]?.toUpperCase() ?? "#";
  return /[A-Z]/.test(ch) ? ch : "#";
}
