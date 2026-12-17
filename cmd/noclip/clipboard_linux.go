package main

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xfixes"
	"github.com/jezek/xgb/xproto"
)

type linuxClip struct{ wayland, gnome bool }

func markDownload(string) error { return nil }

func systemClipboard() (clipboard, error) {
	desktop := strings.ToLower(os.Getenv("XDG_CURRENT_DESKTOP"))
	c := linuxClip{os.Getenv("WAYLAND_DISPLAY") != "", strings.Contains(desktop, "gnome")}
	if c.gnome {
		return nil, errors.New("GNOME에서는 포함된 NoClip Shell 확장을 사용하세요")
	}
	bins := []string{"zenity"}
	if c.wayland {
		bins = append(bins, "wl-paste", "wl-copy", "printf")
	} else if os.Getenv("DISPLAY") != "" {
		bins = append(bins, "xclip")
	} else {
		return nil, errors.New("그래픽 세션에서 실행하세요")
	}
	for _, bin := range bins {
		if _, err := exec.LookPath(bin); err != nil {
			return nil, err
		}
	}
	return c, nil
}

func (c linuxClip) Watch(ctx context.Context, out chan<- struct{}) error {
	if c.wayland {
		// Ignore the compositor's initial selection, including an empty one.
		// The child only signals a change. Read the current type separately.
		cmd := exec.CommandContext(ctx, "wl-paste", "--watch", "printf", ".")
		pipe, err := cmd.StdoutPipe()
		if err != nil {
			return err
		}
		if err = cmd.Start(); err != nil {
			return err
		}
		first := true
		var sig [1]byte
		for {
			if _, err = io.ReadFull(pipe, sig[:]); err != nil {
				break
			}
			if first {
				first = false
				continue
			}
			notify(out)
		}
		return cmd.Wait()
	}
	conn, err := xgb.NewConn()
	if err != nil {
		return err
	}
	defer conn.Close()
	if err = xfixes.Init(conn); err != nil {
		return err
	}
	if _, err := xfixes.QueryVersion(conn, 5, 0).Reply(); err != nil {
		return err
	}
	atom, err := xproto.InternAtom(conn, false, 9, "CLIPBOARD").Reply()
	if err != nil {
		return err
	}
	root := xproto.Setup(conn).DefaultScreen(conn).Root
	if err := xfixes.SelectSelectionInputChecked(conn, root, atom.Atom, xfixes.SelectionEventMaskSetSelectionOwner).Check(); err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, conn.Close)
	defer stop()
	for ctx.Err() == nil {
		event, err := conn.WaitForEvent()
		if err != nil || event == nil {
			return errWatch
		}
		if e, ok := event.(xfixes.SelectionNotifyEvent); ok && e.Owner != 0 {
			notify(out)
		}
	}
	return ctx.Err()
}

func (c linuxClip) get(mime string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var cmd *exec.Cmd
	switch {
	case c.wayland && mime == "TARGETS":
		cmd = exec.CommandContext(ctx, "wl-paste", "--list-types")
	case c.wayland:
		cmd = exec.CommandContext(ctx, "wl-paste", "--no-newline", "--type", mime)
	default:
		cmd = exec.CommandContext(ctx, "xclip", "-selection", "clipboard", "-o", "-target", mime)
	}
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err = cmd.Start(); err != nil {
		return "", err
	}
	limit := 2 * maxText
	if mime == gnomeFiles || mime == uris {
		limit = 1 << 20
	}
	b, err := io.ReadAll(io.LimitReader(pipe, int64(limit)+1))
	pipe.Close()
	if cmd.Wait() != nil || err != nil || len(b) > limit {
		return "", errSkip
	}
	return string(b), nil
}
func (c linuxClip) Read() (value, error) {
	raw, err := c.get("TARGETS")
	if err != nil {
		return value{}, err
	}
	types := map[string]bool{}
	for _, m := range strings.Split(raw, "\n") {
		types[strings.TrimSpace(m)] = true
	}
	if types["x-kde-passwordManagerHint"] || types["application/x-keepassxc"] {
		return value{}, errSkip
	}
	if types["application/x-kde-cutselection"] {
		if cut, err := c.get("application/x-kde-cutselection"); err != nil || strings.HasPrefix(cut, "1") {
			return value{}, errSkip
		}
	}
	for _, m := range []string{gnomeFiles, uris, "text/plain;charset=utf-8", "text/plain;charset=UTF-8", "UTF8_STRING", "text/plain"} {
		if !types[m] {
			continue
		}
		data, err := c.get(m)
		if err != nil {
			return value{}, err
		}
		if m == gnomeFiles || m == uris {
			return fileSelection(m, data)
		}
		return value{text: data}, nil
	}
	return value{}, errSkip
}
func (c linuxClip) Write(v value) error {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	mime, data := mimeData(v, c.gnome)
	var cmd *exec.Cmd
	if c.wayland {
		cmd = exec.CommandContext(ctx, "wl-copy", "--type", mime)
	} else {
		if len(v.paths) == 0 {
			mime = "UTF8_STRING"
		}
		cmd = exec.CommandContext(ctx, "xclip", "-selection", "clipboard", "-in", "-target", mime)
	}
	cmd.Stdin = strings.NewReader(data)
	return cmd.Run()
}
