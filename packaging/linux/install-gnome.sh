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

# Match the single private or shared IPv4 address accepted by NoClip.
# Never pass "any", a subnet or an option to either firewall.
valid_peer_ip() {
    printf '%s\n' "$1" | LC_ALL=C awk -F '[.]' '
        NF != 4 { exit 1 }
        {
            for (i = 1; i <= 4; i++)
                if ($i !~ /^(0|[1-9][0-9]?[0-9]?)$/ || $i > 255) exit 1
            if ($1 == 10 || ($1 == 172 && $2 >= 16 && $2 <= 31) ||
                ($1 == 192 && $2 == 168) || ($1 == 100 && $2 >= 64 && $2 <= 127)) exit 0
            exit 1
        }'
}

has_firewall_tool() {
    # Some desktop sessions leave sbin out of the user's PATH.
    command -v "$1" >/dev/null 2>&1 || [ -x "/usr/sbin/$1" ] || [ -x "/sbin/$1" ]
}

allow_iptables_peer() {
    # Check access before treating a missing rule as a reason to insert one.
    sudo iptables -w 5 -S INPUT >/dev/null || return 1
    set -- -s "$1" -p tcp --dport 47381 -j ACCEPT
    if sudo iptables -w 5 -C INPUT "$@" 2>/dev/null; then
        return 0
    else
        [ "$?" -eq 1 ] || return 1
    fi
    sudo iptables -w 5 -I INPUT "$@"
}

# Restore just this peer's rule after the system firewall has loaded. Never
# snapshot other applications' rules or run a user-writable file at boot.
persist_iptables_peer() {
    [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1 || return 1
    case "$1" in ''|*[!0-9.]*) return 1 ;; esac
    unit="noclip-iptables-$1.service"
    unit_path="/etc/systemd/system/$unit"
    unit_text=$(cat <<EOF
[Unit]
Description=Restore NoClip TCP 47381 access for $1
After=netfilter-persistent.service nftables.service iptables.service

[Service]
Type=oneshot
Environment=PATH=/usr/sbin:/usr/bin:/sbin:/bin
NoNewPrivileges=yes
ProtectSystem=full
ProtectHome=yes
ExecCondition=/bin/sh -c 'command -v iptables >/dev/null && ! command -v ufw >/dev/null'
ExecStart=:/bin/sh -c 'iptables -w 5 -C INPUT "\$@" 2>/dev/null || { [ "\$?" -eq 1 ] && exec iptables -w 5 -I INPUT "\$@"; }' noclip -s $1 -p tcp --dport 47381 -j ACCEPT

[Install]
WantedBy=multi-user.target
EOF
    ) || return 1

    if [ -e "$unit_path" ] || [ -L "$unit_path" ]; then
        # Do not replace a local administrator's unit or follow a symlink.
        if [ -L "$unit_path" ] || [ ! -f "$unit_path" ] || [ "$(cat "$unit_path")" != "$unit_text" ]; then
            echo "$unit_path 파일이 이미 있어 변경하지 않았습니다." >&2
            return 1
        fi
    else
        printf '%s\n' "$unit_text" | sudo install -o root -g root -m 0644 /dev/stdin "$unit_path" || return 1
    fi
    sudo systemctl enable "$unit"
}

configure_firewall() {
    [ -t 0 ] || return 0
    if has_firewall_tool ufw; then
        firewall=UFW
    elif has_firewall_tool iptables; then
        firewall=iptables
    else
        return 0
    fi
    if [ "$firewall" = iptables ]; then
        echo "허용하면 systemd를 사용하는 PC에서 재부팅 후에도 이 규칙을 복원합니다."
    fi
    printf '%s에서 상대 PC의 NoClip 연결(TCP 47381)을 허용할까요? [y/N] ' "$firewall"
    IFS= read -r answer || return 0
    case "$answer" in y|Y) ;; *) return 0 ;; esac

    if ! command -v sudo >/dev/null 2>&1; then
        echo "sudo를 찾지 못해 방화벽 설정을 건너뜁니다." >&2
        return 0
    fi
    if [ "$firewall" = UFW ]; then
        if ! status=$(LC_ALL=C sudo ufw status); then
            echo "UFW 상태를 확인하지 못했습니다. README에서 수동 설정 방법을 확인하세요." >&2
            return 0
        fi
        case "$status" in
            'Status: active'*) ;;
            'Status: inactive'*) echo "UFW가 꺼져 있어 방화벽 설정을 건너뜁니다."; return 0 ;;
            *) echo "UFW 상태를 알 수 없어 방화벽 설정을 건너뜁니다." >&2; return 0 ;;
        esac
    fi

    while :; do
        printf '연결을 허용할 상대 PC의 IPv4 주소를 입력하세요. Enter를 누르면 건너뜁니다. '
        IFS= read -r peer || return 0
        [ -n "$peer" ] || return 0
        if valid_peer_ip "$peer"; then break; fi
        echo "상대 PC의 NoClip 메뉴에 표시된 사설 또는 VPN IPv4 주소 하나를 입력하세요."
    done
    if [ "$firewall" = UFW ]; then
        if sudo ufw allow proto tcp from "$peer" to any port 47381; then
            echo "UFW에 $peer 주소의 TCP 47381 허용 규칙을 적용했습니다."
            return 0
        fi
    elif allow_iptables_peer "$peer"; then
        echo "iptables에 $peer 주소의 TCP 47381 허용 규칙을 적용했습니다."
        if persist_iptables_peer "$peer"; then
            echo "재부팅 시 이 규칙을 복원하도록 $unit 서비스를 활성화했습니다."
        else
            echo "재부팅 후 자동 복원을 설정하지 못했습니다. systemd와 관리자 권한을 확인하세요." >&2
        fi
        return 0
    fi
    echo "규칙을 추가하지 못했습니다. README에서 수동 설정 방법을 확인하세요." >&2
}

configure_firewall

if gnome-extensions info "$uuid" >/dev/null 2>&1 && gnome-extensions enable "$uuid"; then
    echo "GNOME 상단 패널에서 NoClip 아이콘을 확인하세요."
fi
echo "아이콘이 보이지 않으면 로그아웃 후 다시 로그인하고 앱 목록에서 NoClip을 실행하세요."
