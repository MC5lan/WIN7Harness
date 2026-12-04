#!/usr/bin/env bash
set -euo pipefail

TAG="${TAG:?TAG is required}"
ASSETS_DIR="${ASSETS_DIR:-release-assets}"
GITEE_TOKEN="${GITEE_TOKEN:?GITEE_TOKEN is required}"
VER="${TAG#v}"
REPO="mc5lan/WIN7Harness"
API="https://gitee.com/api/v5/repos/$REPO"

command -v jq >/dev/null || { echo "jq is required" >&2; exit 1; }
[ -d "$ASSETS_DIR" ] || { echo "assets dir not found: $ASSETS_DIR" >&2; exit 1; }

BIG=(
  "WIN7Harness-v${VER}-amd64-Setup.exe"
  "WIN7Harness-v${VER}-386-Setup.exe"
  "WIN7Harness-v${VER}-amd64-win7.zip"
  "WIN7Harness-v${VER}-386-win7.zip"
)

for name in "${BIG[@]}"; do
  path="$ASSETS_DIR/$name"
  [ -f "$path" ] || { echo "missing asset: $name" >&2; exit 1; }
  if compgen -G "$path.*" >/dev/null; then
    echo "parts exist: $name"
  else
    split -b 20m --numeric-suffixes=1 --suffix-length=3 "$path" "$path."
    echo "split: $name"
  fi
done

write_join() {
  local out="$1"; shift
  {
    echo '@echo off'
    echo 'cd /d "%~dp0"'
    for target in "$@"; do
      parts=( "$ASSETS_DIR/$target".* )
      [ -e "${parts[0]}" ] || continue
      line='copy /b '
      first=1
      for p in "${parts[@]}"; do
        if [ "$first" -eq 0 ]; then line+=' + '; fi
        line+="\"$(basename "$p")\""
        first=0
      done
      line+=" \"$target\""
      echo "$line"
    done
    echo 'echo Merge complete.'
  } > "$ASSETS_DIR/$out"
}
write_join JOIN-amd64.bat "WIN7Harness-v${VER}-amd64-Setup.exe" "WIN7Harness-v${VER}-amd64-win7.zip"
write_join JOIN-386.bat "WIN7Harness-v${VER}-386-Setup.exe" "WIN7Harness-v${VER}-386-win7.zip"

cat > "$ASSETS_DIR/README-GITEE.txt" <<EOF
WIN7 Harness $TAG - Gitee mirror
================================

Run WIN7Harness-Gitee-Downloader.exe: it detects x64/x86, downloads the
matching split parts, verifies SHA-256 and starts the installer.

Manual merge: run JOIN-amd64.bat or JOIN-386.bat in this directory.
Do not mix parts from different files.

GitHub original: https://github.com/MC5lan/WIN7Harness/releases/tag/$TAG
EOF

cat > "$ASSETS_DIR/gitee-body.txt" <<EOF
WIN7 Harness $TAG

GitHub original: https://github.com/MC5lan/WIN7Harness/releases/tag/$TAG
See README-GITEE.txt for split installers and join scripts.
EOF

UPLOAD=(
  latest.json
  SHA256SUMS.txt
  WIN7Harness-386.exe
  WIN7Harness-amd64.exe
  WIN7Harness-Gitee-Downloader.exe
  README-GITEE.txt
  JOIN-amd64.bat
  JOIN-386.bat
)
for name in "${BIG[@]}"; do
  for p in "$ASSETS_DIR/$name".*; do
    [ -e "$p" ] && UPLOAD+=( "$(basename "$p")" )
  done
done

: > "$ASSETS_DIR/GITEE-SHA256SUMS.txt"
for n in "${UPLOAD[@]}"; do
  [ -f "$ASSETS_DIR/$n" ] && sha256sum "$ASSETS_DIR/$n" | sed "s|$ASSETS_DIR/||" >> "$ASSETS_DIR/GITEE-SHA256SUMS.txt"
done
UPLOAD+=( GITEE-SHA256SUMS.txt )

release_json="$(curl -sS -H "Authorization: token $GITEE_TOKEN" "$API/releases/tags/$TAG")"
release_id="$(printf '%s' "$release_json" | jq -r '.id // empty')"
if [ -z "$release_id" ]; then
  echo "creating Gitee release"
  release_json="$(curl -sS -X POST \
    --data-urlencode "access_token=$GITEE_TOKEN" \
    --data-urlencode "tag_name=$TAG" \
    --data-urlencode "name=WIN7 Harness $TAG" \
    --data-urlencode "target_commitish=main" \
    --data-urlencode "prerelease=false" \
    --data-urlencode "body@$ASSETS_DIR/gitee-body.txt" \
    "$API/releases")"
  release_id="$(printf '%s' "$release_json" | jq -r '.id // empty')"
  [ -n "$release_id" ] || { echo "create failed: $release_json" >&2; exit 1; }
fi
echo "Gitee release id=$release_id"

mapfile -t existing < <(printf '%s' "$release_json" | jq -r '.assets[]?.name // empty')
for n in "${UPLOAD[@]}"; do
  f="$ASSETS_DIR/$n"
  [ -f "$f" ] || { echo "missing $n"; continue; }
  if printf '%s\n' "${existing[@]}" | grep -Fxq "$n"; then
    echo "skip existing $n"
    continue
  fi
  echo "uploading $n"
  curl -sS --connect-timeout 30 --max-time 900 --retry 2 --retry-delay 5 \
    -F "access_token=$GITEE_TOKEN" -F "file=@$f" \
    "$API/releases/$release_id/attach_files" > /dev/null
done

final="$(curl -sS -H "Authorization: token $GITEE_TOKEN" "$API/releases/$release_id")"
for n in "${UPLOAD[@]}"; do
  printf '%s' "$final" | jq -e --arg n "$n" '.assets[] | select(.name == $n)' > /dev/null || {
    echo "Gitee asset missing: $n" >&2
    exit 1
  }
done
echo "Gitee sync complete"
