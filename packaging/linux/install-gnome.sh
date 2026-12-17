#!/bin/sh
set -eu
cd "$(dirname "$0")"
uuid=noclip@local
case "$(uname -m)" in
    aarch64|arm64) arch=arm64 ;;
    x86_64|amd64) arch=amd64 ;;
    armv7*|armv8l) arch=armv7 ;;
    *) echo "지원하지 않는 CPU입니다." >&2; exit 1 ;;
esac
for name in gnome-shell gnome-extensions zenity; do
    if ! command -v "$name" >/dev/null; then
        echo "$name 패키지를 먼저 설치하세요." >&2
        exit 1
    fi
done
major=$(LC_ALL=C gnome-shell --version | sed -E 's/^[^0-9]*([0-9]+).*/\1/')
case "$major" in
    42|43|44) source=gnome/legacy ;;
    45|46|47|48|49|50|51) source=gnome ;;
    *) echo "지원하지 않는 GNOME Shell 버전입니다." >&2; exit 1 ;;
esac
binary=bin/noclip-$arch
test -f "$binary" || { echo "$binary 실행 파일이 없습니다." >&2; exit 1; }
test -s gnome/noclip.svg || { echo "NoClip 아이콘 파일이 없습니다." >&2; exit 1; }
printf 'GNOME %s  %s  %s\n' "$major" "$arch" "$source"
if [ "${1:-}" = --check ]; then exit 0; fi
if [ "$(id -u)" = 0 ]; then echo "sudo 없이 로그인한 사용자로 실행하세요." >&2; exit 1; fi
data="${XDG_DATA_HOME:-$HOME/.local/share}"
case "$data" in
    /*) ;;
    *) echo "XDG_DATA_HOME에는 절대 경로가 필요합니다." >&2; exit 1 ;;
esac
case "$data" in
    *'
'*) echo "설치 경로에 줄바꿈을 사용할 수 없습니다." >&2; exit 1 ;;
esac
dest="$data/gnome-shell/extensions/$uuid"
if [ "${1:-}" != --stage-only ] && gnome-extensions info "$uuid" >/dev/null 2>&1; then
    gnome-extensions disable "$uuid" || exit 1
fi
install -d -m 700 "$dest"
install -m 644 "$source/metadata.json" "$source/extension.js" gnome/noclip.svg gnome/COPYING "$dest/"
install -m 700 "$binary" "$dest/noclip"
echo "설치 위치  $dest"

# A real executable link works in Files even when .desktop files open as text.
# Keep the application entry independent of the extracted package.
apps="$data/applications"
icons="$data/icons/hicolor/scalable/apps"
mkdir -p "$apps" "$icons"
install -m 644 gnome/noclip.svg "$icons/noclip.svg"
exe=$(printf '%s' "$dest/noclip" | sed 's/["`$\\]/\\&/g; s/\\/\\\\/g; s/%/%%/g')
entry=$(mktemp "$apps/.noclip.XXXXXX")
trap 'rm -f -- "$entry"' EXIT
cat > "$entry" <<EOF
[Desktop Entry]
Type=Application
Name=NoClip
Comment=Share the clipboard with a paired computer
Comment[ko]=등록한 기기와 클립보드를 공유합니다
Exec="$exe" --launch
Icon=noclip
Terminal=false
StartupNotify=false
Categories=Utility;
Keywords=Clipboard;Files;Share;
Keywords[ko]=클립보드;복사;붙여넣기;파일;공유;
EOF
chmod 644 "$entry"
mv -fT -- "$entry" "$apps/noclip.desktop"
trap - EXIT
if [ ! -e ./NoClip ] && [ ! -L ./NoClip ]; then
    ln -s -- "$dest/noclip" ./NoClip || echo "GNOME 앱 목록에서 NoClip을 실행하세요." >&2
fi
if [ -L ./NoClip ] && [ "$(readlink ./NoClip)" = "$dest/noclip" ]; then
    echo "파일 앱에서 실행  $(pwd)/NoClip"
    if [ "${1:-}" != --stage-only ] && command -v gio >/dev/null; then
        gio set ./NoClip metadata::custom-icon-name noclip 2>/dev/null || true
    fi
else
    echo "기존 파일은 유지했습니다. GNOME 앱 목록에서 NoClip을 실행하세요." >&2
fi
echo "GNOME 앱 목록에서 NoClip을 검색해도 됩니다."
if [ "${1:-}" = --stage-only ]; then exit 0; fi

if gnome-extensions info "$uuid" >/dev/null 2>&1 && gnome-extensions enable "$uuid"; then
    echo "GNOME 상단 패널에서 NoClip 아이콘을 확인하세요."
fi
echo "아이콘이 보이지 않으면 로그아웃 후 다시 로그인하고 앱 목록에서 NoClip을 실행하세요."
