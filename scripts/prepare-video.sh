#!/bin/sh
set -eu

# Converts an input video into a LiveKit-ready H.264 Annex B loop (§6.10).
# Usage: ./scripts/prepare-video.sh input.mp4 sim/media/drone_a.h264

if [ "$#" -lt 2 ]; then
  echo "Usage: $0 <input.mp4> <output.h264>" >&2
  exit 1
fi

INPUT="$1"
OUTPUT="$2"
mkdir -p "$(dirname "$OUTPUT")"

ffmpeg -i "$INPUT" -an -r 30 -vf scale=1280:720 -c:v libx264 -profile:v baseline \
  -pix_fmt yuv420p -bf 0 -g 30 -x264-params repeat-headers=1 \
  -b:v 800k -maxrate 800k -bufsize 400k -f h264 "$OUTPUT"

echo "Prepared $OUTPUT"
