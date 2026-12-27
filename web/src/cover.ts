// Deterministic placeholder cover: no image files, no network requests. The
// gradient is derived from the stable release id + title so the same record
// always gets the same colour on every client.
export function coverGradient(seed: string): string {
  let hash = 0
  for (let i = 0; i < seed.length; i++) {
    hash = (hash * 31 + seed.charCodeAt(i)) >>> 0
  }
  const hue = hash % 360
  const hue2 = (hue + 42) % 360
  return `linear-gradient(135deg, hsl(${hue} 58% 46%), hsl(${hue2} 45% 22%))`
}

export function coverSeed(releaseId: string, title: string): string {
  return `${releaseId}::${title}`
}

export function coverInitial(title: string): string {
  const trimmed = title.trim()
  return trimmed ? Array.from(trimmed)[0] : '♪'
}
