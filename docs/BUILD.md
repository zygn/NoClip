# NoClip 빌드

Go 1.25 이상이 필요합니다. 1.0 배포본은 Go 1.27.5로 빌드했습니다. 명령은 저장소 루트에서 실행합니다. Windows와 Linux 모두 같은 빌드 도구를 사용합니다.

## 저장소 받기

```sh
git clone https://github.com/zygn/NoClip.git
cd NoClip
```

## 실행 파일 패키지 만들기

```sh
go mod download
go mod verify
go run ./tools/release
```

빌드 도구가 Windows 리소스를 생성하고 네 대상에 맞춰 컴파일한 뒤 `dist/`에 파일을 만듭니다. 결과물은 자동으로 업로드되지 않습니다.

| 결과물 | 내용 |
| --- | --- |
| `NoClip-v1.0-Windows-x64.zip` | GUI 실행 파일, 사용 설명서, 라이선스 |
| `NoClip-v1.0-Linux.tar.gz` | x86-64, ARM64, ARMv7 실행 파일, 설치 스크립트, GNOME 확장 소스, 사용 설명서, 라이선스 |
| `SHA256SUMS` | 두 압축본의 SHA-256 해시 |

Linux에서는 `dist`에서 `sha256sum -c SHA256SUMS`로 검사합니다. Windows에서는 `Get-FileHash -Algorithm SHA256 .\dist\*.zip` 결과를 `SHA256SUMS`와 비교합니다.

## 개발과 테스트

```sh
go generate ./cmd/noclip
go test -count=1 -timeout 90s ./...
go vet ./...
```

Windows에서 창 아이콘을 검증하는 테스트가 있으므로 처음에는 리소스를 먼저 생성하세요. 생성된 `ui_windows_amd64.syso`는 Git에서 제외합니다. Windows 테스트는 임시 레지스트리 키만 사용합니다. 별도 표시 환경이 필요한 클립보드와 GTK 테스트는 기본적으로 건너뜁니다.

운영체제별 실행 파일만 만들려면 해당 운영체제에서 다음 명령을 사용하세요.

```powershell
go build -trimpath -ldflags="-H=windowsgui -s -w" -o NoClip.exe ./cmd/noclip
```

```sh
go build -trimpath -o noclip ./cmd/noclip
```

GNOME에서는 패널 확장이 클립보드에 접근합니다. 데스크톱에서 기능 전체를 사용하려면 Linux 배포본을 풀고 그 안에서 `sh install-gnome.sh`를 실행하세요.

## 소스 구조

| 경로 | 역할 |
| --- | --- |
| `cmd/noclip/` | 네트워크, 기기 승인, 클립보드, 파일 전송, 트레이, 설정 및 테스트 |
| `assets/` | 원본 아이콘과 플랫폼별 Go 임베딩 |
| `gnome/` | GNOME 45 이상과 42~44용 확장 |
| `packaging/linux/` | 사용자 계정에 설치하는 스크립트 |
| `tools/release/` | 교차 컴파일과 압축 파일 생성 |
| `licenses/` | 외부 라이브러리 라이선스 원문 |

## GitHub에서 배포할 때

`.github/workflows/ci.yml`은 Windows와 Linux에서 빌드와 테스트를 실행합니다. 버전 태그를 푸시하거나 워크플로를 직접 실행하면 배포 패키지를 Actions 아티팩트로 저장합니다. GitHub Releases 게시는 별도 단계입니다. 공개 시에는 태그에 대응하는 소스와 함께 두 패키지와 `SHA256SUMS`를 같은 릴리스에 첨부하세요.
