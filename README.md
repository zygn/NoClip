<p align="center">
  <img src="assets/NoClip.png" width="104" height="104" alt="NoClip">
</p>

<h1 align="center">NoClip</h1>

<p align="center">한 PC에서 <kbd>Ctrl</kbd> + <kbd>C</kbd>, 다른 PC에서 <kbd>Ctrl</kbd> + <kbd>V</kbd></p>
<p align="center">Windows x64 &nbsp; | &nbsp; GNOME Wayland / X11 &nbsp; | &nbsp; Linux x86-64, ARM64, ARMv7</p>

NoClip은 두 PC 사이에서 텍스트와 파일을 양방향으로 공유하는 트레이 앱입니다. 두 기기가 직접 연결되므로 별도의 중계 서버나 계정이 필요 없습니다.

## 시작하기

[GitHub Releases](https://github.com/zygn/NoClip/releases)에서 운영체제에 맞는 1.0 배포본을 받으세요. 소스에서 직접 빌드하려면 [빌드 안내](docs/BUILD.md)를 참고하세요.

| 운영체제 | 파일 | 실행 방법 |
| --- | --- | --- |
| Windows x64 | [NoClip-v1.0-Windows-x64.zip](https://github.com/zygn/NoClip/releases/download/1.0.0/NoClip-v1.0-Windows-x64.zip) | 압축을 풀고 `NoClip.exe`를 실행합니다. |
| Linux GNOME | [NoClip-v1.0-Linux.tar.gz](https://github.com/zygn/NoClip/releases/download/1.0.0/NoClip-v1.0-Linux.tar.gz) | 압축을 푼 폴더의 터미널 경로에서 `./install-gnome.sh`를 실행합니다. |

1. 두 PC에서 NoClip을 실행합니다. Windows에서는 트레이 아이콘을 우클릭하고 GNOME에서는 상단 패널 아이콘을 누릅니다.
2. 한쪽에서 **IP로 연결하기**를 누르고 다른 PC의 **내 IP**에 표시된 주소를 입력합니다.
3. 두 기기의 확인 코드와 IP를 비교합니다. 요청한 기기가 맞으면 받는 쪽에서 **확인**을 누릅니다.
4. **공유 중**이 표시되면 텍스트나 파일을 복사합니다. 파일은 수신 알림이 뜬 뒤 원하는 폴더에서 붙여넣습니다.

> [!IMPORTANT]
> 복사하는 순간 상대 PC로 전송됩니다. 비밀번호, 인증 코드, 개인 문서를 다룰 때는 먼저 **공유 일시 중지**를 선택하세요.

## 자주 쓰는 기능

- 트레이와 상단 패널 아이콘은 공유 중일 때 원래 색으로, 연결 대기 중이거나 공유가 멈췄을 때 회색으로 표시됩니다.
- 한쪽에서 **공유 일시 중지**를 누르면 상대 PC에도 **상대 PC에서 공유 일시 중지됨**이 표시됩니다. 중지한 PC에서 **공유 다시 시작**을 누르면 양방향 공유가 재개됩니다.
- **수신 한도**에서 파일 수와 총용량을 한 번에 조절합니다. 한쪽에서 바꾸면 양쪽에 반영됩니다. 초기 한도는 32개와 64 MiB입니다.
- **폴더 보내기**에서 폴더를 선택하면 상대 PC에 저장 위치 선택 창이 뜹니다. 상대가 위치를 선택하면 하위 폴더까지 한 번에 보냅니다. 취소하면 전송되지 않습니다.
- **클립보드 공유 범위 설정**은 Ctrl+C로 보낼 수 있는 파일의 위치를 정합니다. 일반 파일을 복사할 때는 저장 위치를 묻지 않습니다.
- Windows에서는 **로그온시 자동 시작**을 체크합니다. GNOME은 확장이 활성화되어 있으면 로그인할 때 실행됩니다.
- Linux의 **서비스 종료**로 프로세스와 패널 아이콘을 닫습니다. 파일 앱의 **NoClip** 바로가기나 앱 목록에서 다시 실행할 수 있습니다.

## 지원 범위

한 번에 한 기기와 연결합니다. 상대 PC의 IP를 입력하면 됩니다. 신뢰하는 상대에게만 접근을 허용하세요. 공인 IP로 직접 연결할 수는 없습니다.

두 PC가 서로 다른 네트워크에 있다면 Tailscale과 같은 VPN 서비스 이용을 권장합니다.

클립보드로 일반 텍스트와 파일을 공유할 수 있습니다. 폴더는 메뉴에서 **폴더 보내기**로 전송합니다. 서식 있는 텍스트와 클립보드에 직접 복사한 이미지 데이터는 지원하지 않습니다. 스크린샷은 파일로 저장한 뒤 보낼 수 있습니다.

[설치와 문제 해결](docs/USAGE.md) | [직접 빌드하기](docs/BUILD.md) | [연결과 데이터 처리](docs/PROTOCOL.md) | [변경 기록](CHANGELOG.md)

## 제거하기

종료하면 수신한 임시 파일이 삭제됩니다. 보관할 파일은 먼저 원하는 폴더에 붙여넣으세요.

### Windows

1. 트레이에서 NoClip 아이콘을 우클릭하고 **로그온시 자동 시작**이 체크되어 있으면 해제합니다.
2. **종료**를 누른 뒤 `NoClip.exe`와 직접 만든 바로가기를 삭제합니다.

### Linux GNOME

**서비스 종료**만 누르면 다음 로그인 때 다시 실행됩니다. 완전히 제거하려면 설치한 사용자 계정으로 터미널에서 다음 명령을 실행하세요. `sudo`는 필요하지 않습니다.

```sh
gnome-extensions disable noclip@local
gnome-extensions uninstall noclip@local

data="${XDG_DATA_HOME:-$HOME/.local/share}"
rm -f -- "$data/applications/noclip.desktop" "$data/icons/hicolor/scalable/apps/noclip.svg"
```

압축을 푼 폴더에 남은 `NoClip` 바로가기도 삭제하세요. GNOME 확장 없이 실행 파일을 직접 사용했다면 트레이에서 **서비스 종료**를 누르고 해당 실행 파일만 삭제하면 됩니다.

### 설정과 기기 키 삭제 (선택)

재설치 후 기존 기기와 다시 연결하려면 설정 파일을 남겨 두세요. 등록 정보와 설정까지 지우려면 앱을 종료한 뒤 아래 폴더에서 `peer.json`과 `identity.key`를 삭제하세요.

| 운영체제 | 설정 폴더 |
| --- | --- |
| Windows | `%LOCALAPPDATA%\noclip` |
| Linux | `~/.config/noclip` 또는 `XDG_CONFIG_HOME`을 지정한 경우 `$XDG_CONFIG_HOME/noclip` |

기기 키를 삭제한 뒤 재설치하면 새 키가 생성됩니다. 상대 PC에서도 **기기 등록 해제**를 누른 다음 다시 연결하세요.

## 기여자

Codex

## 라이선스

| 범위 | 조건 |
| --- | --- |
| Go 앱, 설정 대화상자, 설치 및 빌드 도구 | [MIT](LICENSE) |
| GNOME Shell 확장 코드와 메타데이터 | [GPL-2.0-or-later](gnome/README.md) |
| NoClip 로고와 아이콘 | [별도 권리 안내](assets/NOTICE.md) |
| 외부 라이브러리 | [저작권 및 라이선스 원문](THIRD_PARTY_NOTICES.md) |
