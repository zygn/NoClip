# NoClip 1.0 외부 라이선스

Go 앱과 빌드 스크립트에는 [MIT](LICENSE)를 적용합니다. GNOME Shell 확장의 코드와 메타데이터는 GPL-2.0-or-later입니다. 확장 소스와 GPL 원문은 저장소와 Linux 배포본의 `gnome/` 폴더에 있습니다. [로고와 아이콘](assets/NOTICE.md)은 코드 라이선스에서 제외합니다.

## 실행 파일에 포함된 코드

아래 목록은 Windows x64와 Linux x86-64, ARM64, ARMv7 빌드에 사용한 Go 모듈을 기준으로 작성했습니다. 각 행의 마지막 링크에서 해당 버전의 저작권 표시와 라이선스 전문을 확인할 수 있습니다.

| 구성 요소 | 버전 | 용도 | 라이선스 |
| --- | --- | --- | --- |
| [Go](https://go.dev/) | 1.27.5 | 런타임 및 표준 라이브러리 | [BSD-3-Clause](licenses/Go.txt) |
| [fyne.io/systray](https://github.com/fyne-io/systray) | 1.12.2 | 트레이 메뉴 | [Apache-2.0](licenses/fyne.io-systray.txt) |
| [ncruces/zenity](https://github.com/ncruces/zenity) | 0.10.15 | 대화상자 | [MIT](licenses/github.com-ncruces-zenity.txt) |
| [godbus/dbus](https://github.com/godbus/dbus) | 5.1.0 | D-Bus 통신 | [BSD-2-Clause](licenses/github.com-godbus-dbus-v5.txt) |
| [jezek/xgb](https://github.com/jezek/xgb) | 1.3.1 | Linux X11 연동 | [BSD-3-Clause](licenses/github.com-jezek-xgb.txt) |
| [golang.org/x/image](https://pkg.go.dev/golang.org/x/image) | 0.44.0 | 이미지 처리 | [BSD-3-Clause](licenses/golang.org-x-image.txt) |
| [golang.org/x/sys](https://pkg.go.dev/golang.org/x/sys) | 0.47.0 | Windows 시스템 호출 | [BSD-3-Clause](licenses/golang.org-x-sys.txt) |

## 빌드 도구와 시스템 프로그램

Windows의 버전 정보와 아이콘 리소스를 생성할 때 [goversioninfo 1.7.0](licenses/github.com-josephspurrier-goversioninfo.txt)과 [rsrc 0.10.2](licenses/github.com-akavel-rsrc.txt)를 사용합니다. 두 도구 모두 MIT 라이선스입니다.

`go.mod`에 간접 의존성으로 표시되는 `github.com/dchest/jsmin`은 zenity의 별도 코드 생성 도구용입니다. [JSMin의 사용 제한](https://github.com/dchest/jsmin/blob/v1.0.0/LICENSE)이 있는 이 모듈과 `makefat`은 NoClip의 Windows 및 Linux 실행 파일에 포함되지 않습니다. `go version -m`으로 각 실행 파일의 포함 모듈을 확인할 수 있습니다.

Linux의 GNOME Shell, GJS, GTK와 Zenity 실행 파일 등은 사용자의 시스템에 설치된 버전을 사용합니다. 이 저장소는 해당 프로그램을 함께 배포하지 않습니다. Go 라이브러리 `ncruces/zenity`와 GNOME의 Zenity 실행 파일은 별개 프로젝트입니다.
