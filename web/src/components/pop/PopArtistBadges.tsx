import type { PopArtistCertification } from "../../lib/popGalleryAdapter";

/**
 * 三条差异化几何铭牌（形状 + 颜色双重区分，附完整 aria-label）：
 * - 暗金闭合双环：录音室全集（studioComplete）
 * - 哑光黑胶沟槽弧线：黑胶全集（vinylComplete）
 * - 冷银菱形光点：数字无损全校验（losslessVerified）
 */
export function PopArtistBadges({
  cert,
}: {
  cert?: PopArtistCertification;
}) {
  if (!cert) return null;
  if (!cert.studioComplete && !cert.vinylComplete && !cert.losslessVerified) {
    return null;
  }

  return (
    <span className="pop-artist-badges">
      {cert.studioComplete && (
        <span
          className="pop-badge-mark"
          role="img"
          aria-label="录音室全集已集齐"
          title="录音室全集已集齐"
        >
          <svg
            width="15"
            height="15"
            viewBox="0 0 24 24"
            fill="none"
            stroke="#DFC28C"
            strokeWidth="1.9"
            aria-hidden="true"
          >
            <circle cx="12" cy="12" r="9" />
            <circle cx="12" cy="12" r="4.2" />
            <circle cx="12" cy="12" r="1.4" fill="#DFC28C" />
          </svg>
        </span>
      )}

      {cert.vinylComplete && (
        <span
          className="pop-badge-mark"
          role="img"
          aria-label="黑胶全集达成"
          title="黑胶全集达成"
        >
          <svg
            width="14"
            height="14"
            viewBox="0 0 24 24"
            fill="none"
            stroke="#D4A476"
            strokeWidth="1.9"
            strokeLinecap="round"
            aria-hidden="true"
          >
            <path d="M12 3a9 9 0 0 1 9 9" />
            <path d="M12 7.5a4.5 4.5 0 0 1 4.5 4.5" />
            <circle cx="12" cy="12" r="2" fill="#D4A476" />
          </svg>
        </span>
      )}

      {cert.losslessVerified && (
        <span
          className="pop-badge-mark"
          role="img"
          aria-label="数字无损全校验通过"
          title="数字无损全校验通过"
        >
          <svg
            width="13"
            height="13"
            viewBox="0 0 24 24"
            fill="#C8D6E8"
            aria-hidden="true"
          >
            <path d="M12 2l5.6 10L12 22 6.4 12 12 2z" />
          </svg>
        </span>
      )}
    </span>
  );
}
