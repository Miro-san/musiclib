#!/bin/sh
# 生成一张合成测试专辑（正弦波 + 内嵌标签），用于本地手动试跑 plan/apply。
# 只写到指定的新目录；目录已存在则拒绝（不覆盖）。需要 ffmpeg。
set -eu

dir="${1:-$HOME/music-samples/synthetic-album}"

if ! command -v ffmpeg >/dev/null 2>&1; then
  echo "需要 ffmpeg（macOS: brew install ffmpeg）" >&2
  exit 1
fi
if [ -e "$dir" ]; then
  echo "目标已存在，拒绝覆盖: $dir" >&2
  exit 1
fi

mkdir -p "$dir"
i=1
for title in "雨 (Intro)" "Track Two" "第三首"; do
  n=$(printf '%02d' "$i")
  ffmpeg -nostdin -loglevel error \
    -f lavfi -i "sine=frequency=$((220 * i)):duration=3" \
    -c:a aac \
    -metadata title="$title" \
    -metadata artist="合成歌手" \
    -metadata album="合成专辑" \
    -metadata track="$i/3" \
    -metadata date="2026" \
    "$dir/$n. $title.m4a"
  i=$((i + 1))
done

echo "已生成: $dir"
ls -1 "$dir"
