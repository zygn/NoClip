package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
)

const quitTitle = "서비스 종료"

// GNOME starts NoClip when the user enables the extension.
func (*app) addStartupMenu() {}

// Launchers are short-lived. Only GNOME Shell creates the clipboard worker,
// so double-clicking an icon can never start a competing tray or listener.
func launchDesktop() (bool, error) {
	manual := (len(os.Args) == 2 && os.Args[1] == "--launch") ||
		(len(os.Args) == 1 && filepath.Base(os.Args[0]) == "NoClip")
	inGNOME := strings.Contains(strings.ToLower(os.Getenv("XDG_CURRENT_DESKTOP")), "gnome")
	if !manual && !(len(os.Args) == 1 && inGNOME) {
		return false, nil
	}
	bus, err := dbus.ConnectSessionBus()
	if err != nil {
		return true, errors.New("GNOME 데스크톱에 로그인한 뒤 실행하세요.")
	}
	defer bus.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	return true, activateNoClip(ctx, bus)
}

func activateNoClip(ctx context.Context, bus *dbus.Conn) error {
	shell := bus.Object("org.gnome.Shell", "/org/gnome/Shell/Extensions/NoClip")
	activate := func() error {
		return shell.CallWithContext(ctx, "org.gnome.Shell.Extensions.NoClip.Activate", 0).Err
	}
	if err := activate(); err == nil {
		return nil
	} else {
		var de dbus.Error
		if !errors.As(err, &de) || (de.Name != "org.freedesktop.DBus.Error.UnknownMethod" &&
			de.Name != "org.freedesktop.DBus.Error.UnknownObject" && de.Name != "org.freedesktop.DBus.Error.UnknownInterface") {
			return errors.New("GNOME Shell에 연결할 수 없습니다. 데스크톱 세션과 NoClip 확장을 확인하세요.")
		}
	}
	// An explicitly disabled extension has no activation object yet.
	extensions := bus.Object("org.gnome.Shell", "/org/gnome/Shell")
	var accepted bool
	err := extensions.CallWithContext(ctx, "org.gnome.Shell.Extensions.EnableExtension", 0, "noclip@local").Store(&accepted)
	if err != nil || !accepted {
		return errors.New("Linux 폴더에서 sh install-gnome.sh로 설치한 뒤 로그아웃하고 다시 로그인하세요.")
	}
	tick := time.NewTicker(150 * time.Millisecond)
	defer tick.Stop()
	for {
		if activate() == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return errors.New("GNOME 확장에서 NoClip을 확인하세요. 처음 설치했다면 로그아웃하고 다시 로그인하세요.")
		case <-tick.C:
		}
	}
}
