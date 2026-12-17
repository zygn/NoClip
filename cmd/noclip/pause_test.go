package main

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"
)

// Run the same pinned TLS sessions as the desktop clients without opening
// any network port or accessing a real user's clipboard.
func linkedApps(t *testing.T, paused, legacy bool) (*app, *app, func()) {
	t.Helper()
	return linkedAppsWithPickers(t, paused, legacy, nil, nil)
}

func linkedAppsWithPickers(t *testing.T, paused, legacy bool, first, second folderPicker) (*app, *app, func()) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	t.Cleanup(cancel)
	a, b := testApp(t, ctx), testApp(t, ctx)
	a.pickFolder, b.pickFolder = first, second
	a.sendFolder, b.sendFolder = make(chan struct{}), make(chan struct{})
	a.prefs.Pin, b.prefs.Pin = b.me.id, a.me.id
	a.prefs.Paused = paused
	x, y := net.Pipe()
	done := make(chan error, 2)
	for peer, raw := range map[*app]net.Conn{a: x, b: y} {
		peer.clip = simulate()
		files, err := allowFiles(peer.prefs.Folder)
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			defer files.close()
			defer raw.Close()
			p := peer.settings()
			cfg := peer.me.config(p.Pin, peer == a)
			if legacy && peer == b {
				cfg.NextProtos = []string{protocol}
			}
			c, err := authenticate(ctx, raw, cfg, peer == a)
			if err == nil {
				if supportsPause(c) == legacy {
					err = errors.New("wrong TLS capability")
				} else {
					err = peer.session(ctx, c, &p, files)
				}
			}
			done <- err
		}()
	}
	t.Cleanup(func() {
		x.Close()
		y.Close()
		for range 2 {
			select {
			case err := <-done:
				if t.Failed() {
					t.Log("session ended", err)
				}
			case <-time.After(2 * time.Second):
				t.Error("session stuck")
				return
			}
		}
	})
	return a, b, func() { x.Close() }
}

func waitView(t *testing.T, a *app, status string, sharing bool) {
	t.Helper()
	clip := a.clip.(*fakeClip)
	for until := time.Now().Add(3 * time.Second); time.Now().Before(until); {
		v := a.currentView()
		clip.mu.Lock()
		watching := clip.events != nil
		clip.mu.Unlock()
		if v.Status == status && v.Sharing == sharing && watching == sharing {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("want %q, sharing and watching %v, got %+v", status, sharing, a.currentView())
}

func togglePause(t *testing.T, a *app) {
	t.Helper()
	if err := a.change(func(p *preferences) { p.Paused = !p.Paused }); err != nil {
		t.Fatal(err)
	}
	if !a.signalPause(a.settings().Paused) {
		t.Fatal("pause not delivered")
	}
}

func TestPeerPause(t *testing.T) {
	a, b, disconnect := linkedApps(t, false, false)
	ca, cb := a.clip.(*fakeClip), b.clip.(*fakeClip)
	notice := make(chan string, 2)
	go b.noticeLoop(func(body string) { notice <- body })
	waitView(t, a, "공유 중", true)
	waitView(t, b, "공유 중", true)
	togglePause(t, a)
	waitView(t, b, "상대 PC에서 공유 일시 중지됨", false)
	waitView(t, a, "공유 일시 중지됨", false)
	if b.settings().Paused || !b.currentView().PeerPaused {
		t.Fatal("remote pause changed local preference")
	}
	select {
	case body := <-notice:
		if body != "상대 PC에서 공유를 일시 중지했습니다." {
			t.Fatal(body)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("missing pause notification")
	}
	ca.copy(value{text: "private A"})
	cb.copy(value{text: "private B"})
	togglePause(t, b)
	waitView(t, a, "양쪽 PC에서 공유 일시 중지됨", false)
	waitView(t, b, "양쪽 PC에서 공유 일시 중지됨", false)
	togglePause(t, a)
	waitView(t, a, "상대 PC에서 공유 일시 중지됨", false)
	waitView(t, b, "공유 일시 중지됨", false)
	togglePause(t, b)
	waitView(t, a, "공유 중", true)
	waitView(t, b, "공유 중", true)
	ca.copy(value{text: "new A"})
	if cb.next(t).text != "new A" {
		t.Fatal("replayed a paused copy")
	}
	cb.copy(value{text: "new B"})
	if ca.next(t).text != "new B" {
		t.Fatal("replayed a paused copy")
	}
	disconnect()
	waitView(t, a, "연결 끊김", false)
	waitView(t, b, "연결 끊김", false)
}

func TestReconnectPaused(t *testing.T) {
	a, b, _ := linkedApps(t, true, false)
	waitView(t, a, "공유 일시 중지됨", false)
	waitView(t, b, "상대 PC에서 공유 일시 중지됨", false)
	for _, p := range []*app{a, b} {
		select {
		case <-p.clip.(*fakeClip).ready:
			t.Fatal("started watcher while paused")
		default:
		}
		if len(p.notices) != 0 {
			t.Fatal("repeated pause notice on reconnect")
		}
	}
	togglePause(t, a)
	waitView(t, b, "공유 중", true)
	waitView(t, a, "공유 중", true)
	togglePause(t, a)
	togglePause(t, a)
	waitView(t, b, "공유 중", true)
	waitView(t, a, "공유 중", true)
	b.clip.(*fakeClip).copy(value{text: "resumed"})
	if a.clip.(*fakeClip).next(t).text != "resumed" {
		t.Fatal("rapid resume")
	}
}

func TestLegacyPeer(t *testing.T) {
	a, b, _ := linkedApps(t, false, true)
	waitView(t, a, "공유 중", true)
	waitView(t, b, "공유 중", true)
	a.clip.(*fakeClip).copy(value{text: "legacy"})
	if b.clip.(*fakeClip).next(t).text != "legacy" {
		t.Fatal("legacy data")
	}
	if a.signalPause(true) {
		t.Fatal("sent a control to legacy peer")
	}
	p := testApp(t, t.Context())
	p.prefs.Paused = true
	x, y := net.Pipe()
	defer x.Close()
	defer y.Close()
	if err := syncSession(t.Context(), x, simulate(), nil, true, p); !errors.Is(err, errLegacyPaused) {
		t.Fatal(err)
	}
}
