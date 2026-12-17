package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"fyne.io/systray"
	"github.com/ncruces/zenity"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const quitTitle = "종료"

func launchDesktop() (bool, error) { return false, nil }

const loginKey = "Software\\Microsoft\\Windows\\CurrentVersion\\Run"
const loginName = "NoClip"

type loginEntry struct {
	keyPath string
	exe     string
}

// Only accept a single absolute executable path. In particular, never remove
// commands with extra arguments that someone else registered under this name.
func (e loginEntry) current(k registry.Key) (string, error) {
	raw, kind, err := k.GetStringValue(loginName)
	if errors.Is(err, registry.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	path := strings.TrimSpace(raw)
	if len(path) >= 2 && path[0] == '"' && path[len(path)-1] == '"' {
		path = path[1 : len(path)-1]
	}
	if kind != registry.SZ || !filepath.IsAbs(path) || strings.ContainsRune(path, '"') ||
		(!strings.EqualFold(path, e.exe) && !strings.EqualFold(filepath.Base(path), "NoClip.exe")) {
		return "", errors.New("시작프로그램에 같은 이름으로 등록된 다른 명령이 있습니다.")
	}
	return path, nil
}

func (e loginEntry) enabled() (bool, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, e.keyPath, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer k.Close()
	path, err := e.current(k)
	return err == nil && path != "" && strings.EqualFold(path, e.exe), err
}

func (e loginEntry) set(enable bool) error {
	access := uint32(registry.QUERY_VALUE | registry.SET_VALUE)
	var k registry.Key
	var err error
	cmd := "\"" + e.exe + "\""
	if enable {
		line, convErr := windows.UTF16FromString(cmd)
		if convErr != nil || len(line)-1 > 260 || !filepath.IsAbs(e.exe) || strings.ContainsRune(e.exe, '"') {
			return errors.New("실행 파일을 더 짧은 경로에 두고 다시 시도하세요.")
		}
		k, _, err = registry.CreateKey(registry.CURRENT_USER, e.keyPath, access)
	} else {
		k, err = registry.OpenKey(registry.CURRENT_USER, e.keyPath, access)
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
	}
	if err != nil {
		return err
	}
	defer k.Close()
	path, err := e.current(k)
	if err != nil {
		return err
	}
	if enable {
		// Refresh the path after an upgrade only on explicit opt-in.
		return k.SetStringValue(loginName, cmd)
	}
	if strings.EqualFold(path, e.exe) {
		return k.DeleteValue(loginName)
	}
	return nil
}

func (a *app) addStartupMenu() {
	exe, pathErr := os.Executable()
	entry := loginEntry{loginKey, exe}
	checked, _ := entry.enabled()
	item := systray.AddMenuItemCheckbox("로그온시 자동 시작", "", checked)
	go func() {
		for {
			select {
			case <-a.ctx.Done():
				return
			case <-item.ClickedCh:
				want := !item.Checked()
				err := pathErr
				if err == nil {
					err = entry.set(want)
				}
				on, readErr := entry.enabled()
				if readErr == nil {
					if on {
						item.Check()
					} else {
						item.Uncheck()
					}
					if err == nil && on != want {
						err = errors.New("Windows에서 변경한 설정을 확인할 수 없습니다.")
					}
				} else if err == nil {
					err = readErr
				}
				if err != nil {
					zenity.Error("자동 시작 설정을 변경할 수 없습니다.\n"+err.Error(), zenity.Title("NoClip"), zenity.Context(a.ctx))
				}
			}
		}
	}()
}
