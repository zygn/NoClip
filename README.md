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

### Windows 방화벽 설정

Windows PC에서 첫 연결 요청을 받을 때 방화벽이 연결을 차단한다면 아래 방법 중 하나로 **TCP 47381**을 허용하세요. 이미 연결된다면 추가 설정은 필요 없습니다.

1. `Win + R`을 누르고 `wf.msc`를 실행합니다. 관리자 권한이 필요합니다.
2. **인바운드 규칙**에서 **새 규칙**을 누르고 **사용자 지정**을 선택합니다.
3. **다음 프로그램 경로**에서 실제로 실행하는 `NoClip.exe`를 선택합니다.
4. 프로토콜은 **TCP**, 로컬 포트는 **특정 포트**로 설정하고 `47381`을 입력합니다. 원격 포트는 **모든 포트**로 둡니다.
5. **범위**에서 원격 IP 주소를 **다음 IP 주소**로 제한하고 요청을 보내는 PC의 IPv4 주소를 추가합니다. VPN으로 연결한다면 상대 PC의 VPN 주소를 사용하세요.
6. **연결 허용**을 선택하고 신뢰하는 네트워크의 프로필만 체크합니다. 규칙 이름을 `NoClip TCP 47381`로 지정하고 **마침**을 누릅니다.

마법사로 만든 규칙을 변경하거나 삭제하려면 **인바운드 규칙**에서 `NoClip TCP 47381`을 찾으세요. 실행 파일을 옮기거나 상대 IP가 바뀌면 규칙의 경로와 주소도 확인하세요.

<details>
<summary>관리자 PowerShell로 설정하기</summary>

아래 예시는 개인 네트워크(`Private`)용입니다. 실행 파일 경로와 상대 IP를 실제 값으로 바꾼 뒤 관리자 PowerShell에서 실행하세요.

```powershell
New-NetFirewallRule -Name 'NoClip-TCP-47381' -DisplayName 'NoClip TCP 47381' `
    -Direction Inbound -Action Allow -Profile Private `
    -Program 'C:\NoClip\NoClip.exe' -Protocol TCP -LocalPort 47381 `
    -RemoteAddress '192.168.0.10'
```

추가한 규칙과 허용한 상대 IP를 확인합니다.

```powershell
Get-NetFirewallRule -Name 'NoClip-TCP-47381' | Get-NetFirewallAddressFilter
```

PowerShell로 만든 규칙은 아래 명령으로 삭제할 수 있습니다.

```powershell
Remove-NetFirewallRule -Name 'NoClip-TCP-47381'
```

</details>

처음에 Windows 보안 경고에서 거절하거나 취소했다면 같은 실행 파일에 대한 차단 규칙이 남아 있을 수 있습니다. [Windows 방화벽은 차단 규칙을 우선 적용](https://learn.microsoft.com/ko-kr/windows/security/operating-system-security/network-security/windows-firewall/rules)하므로 **인바운드 규칙**에서 해당 `NoClip.exe`의 기존 규칙도 확인하세요.

### Linux 방화벽 설정

Linux PC가 첫 연결 요청을 받으려면 상대 PC에서 **TCP 47381** 포트로 연결할 수 있어야 합니다. 연결이 하나만 성립해도 양방향으로 공유할 수 있습니다.

터미널에서 `./install-gnome.sh`를 실행하면 **UFW를 우선 사용**합니다. UFW가 설치되어 있지 않을 때만 **iptables**를 사용합니다. 둘 다 없으면 질문 없이 설치를 계속합니다. 설치 스크립트 자체에는 `sudo`를 붙이지 마세요.

```text
UFW에서 상대 PC의 NoClip 연결(TCP 47381)을 허용할까요? [y/N]
```

- **Enter 또는 N**을 누르면 방화벽을 변경하지 않습니다.
- **y**를 선택하고 주소를 묻는 메시지가 나오면 **요청을 보내는 PC의 IPv4 주소**를 입력하세요. VPN을 사용한다면 상대 PC의 VPN 주소를 입력합니다. 입력한 주소 하나에 대해서만 `sudo`로 허용 규칙을 설정합니다. 주소를 비워 두면 건너뜁니다.
- UFW가 설치되어 있지만 꺼져 있거나 상태 확인에 실패하면 iptables로 전환하지 않습니다. 방화벽 설정에 실패해도 NoClip 설치는 계속됩니다.

#### UFW

설치할 때 건너뛰었다면 다음 명령으로 UFW 상태를 확인하세요.

```sh
sudo ufw status
```

`inactive`이면 UFW에 규칙을 추가할 필요가 없습니다. `active`이고 연결 요청이 차단된다면 아래의 `192.168.0.10`을 상대 PC의 IPv4 주소로 바꿔 실행하세요.

```sh
sudo ufw allow proto tcp from 192.168.0.10 to any port 47381
sudo ufw status numbered
```

목록에서 `47381/tcp`에 대해 상대 IP가 허용됐는지 확인하세요. UDP 포트를 열거나 공유기에서 인터넷으로 포트를 공개할 필요는 없습니다.

설치 중 추가한 규칙과 수동으로 추가한 규칙은 앱을 삭제해도 남습니다. 규칙이 더 이상 필요하지 않으면 추가할 때 사용한 IP 주소로 삭제하세요.

```sh
sudo ufw delete allow proto tcp from 192.168.0.10 to any port 47381
```

다른 방화벽 설정은 [Ubuntu 공식 방화벽 안내](https://ubuntu.com/server/docs/how-to/security/firewalls/)를 참고하세요.

#### iptables

UFW가 없고 iptables가 설치되어 있으면 `y`를 선택하고 상대 PC의 IPv4 주소를 입력하세요. 설치 프로그램이 해당 IP의 TCP 47381 연결을 허용하고 **재부팅 시 규칙을 복원하는 systemd 서비스**를 등록합니다. 이전 버전에서 이미 허용했다면 새 `./install-gnome.sh`를 실행해 같은 IP를 입력하세요. 같은 규칙은 중복으로 추가하지 않습니다.

부팅할 때 서비스가 IP별로 한 번 실행됩니다. UFW가 설치되어 있거나 iptables가 없으면 복원을 건너뜁니다. 다른 방화벽 규칙은 저장하거나 복원하지 않습니다. systemd를 사용할 수 없거나 서비스 등록에 실패하면 경고가 표시되며, 현재 적용된 규칙은 재부팅 시 사라질 수 있습니다.

아래 예시의 `192.168.0.10`을 등록한 IP로 바꾸세요. 첫 번째 명령에서 `enabled`가 표시되는지, 두 번째 명령에서 해당 IP의 TCP 47381 허용 규칙이 보이는지 확인합니다.

```sh
systemctl is-enabled noclip-iptables-192.168.0.10.service
sudo iptables -L INPUT -n
```

현재 부팅 세션에만 수동으로 추가하려면 같은 규칙이 없는지 확인한 뒤 다음 명령을 실행하세요.

```sh
sudo iptables -I INPUT -s 192.168.0.10 -p tcp --dport 47381 -j ACCEPT
```

**자동 복원 해제와 규칙 삭제**

앱을 삭제하거나 상대 IP를 바꿔도 이전 서비스와 규칙은 남습니다. 더 이상 허용할 필요가 없는 IP로 등록한 NoClip 서비스를 먼저 삭제하세요. 서비스 없이 규칙만 추가했다면 이 단계는 건너뜁니다.

```sh
sudo systemctl disable noclip-iptables-192.168.0.10.service
sudo rm -- /etc/systemd/system/noclip-iptables-192.168.0.10.service
sudo systemctl daemon-reload
```

현재 적용 중인 규칙도 남아 있다면 같은 IP로 삭제하세요.

```sh
sudo iptables -D INPUT -s 192.168.0.10 -p tcp --dport 47381 -j ACCEPT
```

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

방화벽을 설정했다면 [UFW 규칙](#ufw) 또는 [iptables 자동 복원 서비스와 규칙](#iptables)도 필요에 따라 삭제하세요.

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
