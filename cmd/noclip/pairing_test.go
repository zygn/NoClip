package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestApproval(t *testing.T) {
	for _, answer := range []string{"accept", "reject", "cancel"} {
		t.Run(answer, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
			defer cancel()
			from, to := testApp(t, ctx), testApp(t, ctx)
			l, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.ParseIP("127.0.0.1")})
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			from.prefs.IP = "127.0.0.1"
			waiting := make(chan struct{})
			reply := make(chan bool)
			to.confirm = func(c context.Context, ip, code, folder string) bool {
				if code != pairCode(from.me.id, to.me.id) || ip != "127.0.0.2" || folder != to.prefs.Folder {
					t.Error("wrong peer shown")
				}
				close(waiting)
				select {
				case <-c.Done():
					return false
				case b := <-reply:
					return b
				}
			}
			serverDone := make(chan error, 1)
			go func() {
				raw, err := l.AcceptTCP()
				if err != nil {
					serverDone <- err
					return
				}
				defer raw.Close()
				c, err := to.acceptRequest(ctx, raw)
				if err != nil {
					serverDone <- err
					return
				}
				p := to.settings()
				serverDone <- to.enroll(ctx, c, true, "127.0.0.2", from.me.id, &p)
			}()
			c, err := racePeer(ctx, netip.MustParseAddrPort("127.0.0.2:0"), l.Addr().(*net.TCPAddr).AddrPort(), from.me, "")
			if err != nil {
				t.Fatal(err)
			}
			defer c.NetConn().Close()
			clientDone := make(chan error, 1)
			go func() { p := from.settings(); clientDone <- from.enroll(ctx, c, false, "127.0.0.1", to.me.id, &p) }()
			select {
			case <-waiting:
			case <-ctx.Done():
				t.Fatal("no dialog")
			}
			if to.settings().IP != "" || to.settings().Pin != "" || from.settings().Pin != "" {
				t.Fatal("trusted before confirmation")
			}
			select {
			case <-clientDone:
				t.Fatal("client began without confirmation")
			default:
			}
			if answer == "cancel" {
				c.NetConn().Close()
			} else {
				reply <- answer == "accept"
			}
			a, b := <-serverDone, <-clientDone
			if answer == "accept" {
				if a != nil || b != nil || to.settings().IP != "127.0.0.2" || from.settings().Pin != to.me.id || to.settings().Pin != from.me.id {
					t.Fatal("approval not saved", a, b)
				}
			} else {
				if a == nil || b == nil || to.settings().Pin != "" || from.settings().Pin != "" {
					t.Fatal("reject or disconnect trusted", a, b)
				}
				if answer == "reject" && (!errors.Is(a, errDenied) || !errors.Is(b, errDenied)) {
					t.Fatal("wrong rejection")
				}
			}
			if ctx.Err() != nil {
				t.Fatal("dialog did not close promptly")
			}
		})
	}
}

func TestMergeAfterReconnect(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, b := testApp(t, ctx), testApp(t, ctx)
	a.prefs.Muted = true
	old := a.settings()
	if err := json.Unmarshal([]byte("{\"IP\":\"192.168.1.4\"}"), &old); err != nil || old.Limits != defaults() {
		t.Fatal("migration defaults")
	}
	if err := a.setLimits(limits{Count: 100, MiB: 2048}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if i == 1 {
			if err := b.setLimits(limits{Count: 8, MiB: 16}); err != nil {
				t.Fatal(err)
			}
		}
		x, y := net.Pipe()
		done := make(chan error, 1)
		go func() { done <- a.exchangeLimits(x, true) }()
		err := b.exchangeLimits(y, false)
		e2 := <-done
		x.Close()
		y.Close()
		if err != nil || e2 != nil {
			t.Fatal(err, e2)
		}
		if a.settings().Limits != b.settings().Limits || a.settings().Limits.Count != []int{100, 8}[i] {
			t.Fatal("wrong offline winner")
		}
		if !a.settings().Muted || b.settings().Muted || a.settings().Folder == b.settings().Folder {
			t.Fatal("local settings leaked")
		}
		for _, x := range []*app{a, b} {
			var p preferences
			raw, err := os.ReadFile(x.path)
			if err != nil || json.Unmarshal(raw, &p) != nil || p != x.settings() {
				t.Fatal("settings did not persist")
			}
		}
	}
	if a.mergeLimits(limits{Count: 0, MiB: 200}) == nil || a.mergeLimits(limits{Count: 50, MiB: maxMiB + 1}) == nil {
		t.Fatal("invalid limits")
	}
	a.received(4)
	if len(a.notices) != 0 {
		t.Fatal("mute setting ignored")
	}
}
func TestLargeSelection(t *testing.T) {
	d := t.TempDir()
	st, err := allowFiles(d)
	if err != nil {
		t.Fatal(err)
	}
	defer st.close()
	var paths []string
	for i := 0; i < 33; i++ {
		name := filepath.Join(d, fmt.Sprintf("sample-%d", i))
		if err := os.WriteFile(name, []byte{1, 2}, 0600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, name)
	}
	if _, err := st.collect(paths, defaults()); err == nil {
		t.Fatal("default count")
	}
	l := limits{Count: 33, MiB: 70}
	files, err := st.collect(paths, l)
	if err != nil {
		t.Fatal(err)
	}
	var wire bytes.Buffer
	if err := send(&wire, frame{clock: 1, outgoing: files}, st); err != nil {
		t.Fatal(err)
	}
	copyWire := append([]byte{}, wire.Bytes()...)
	f, err := receive(&wire, l)
	if err != nil {
		t.Fatal(err)
	}
	defer f.incoming.discard()
	if len(f.incoming.paths) != 33 {
		t.Fatal("count")
	}
	if _, err := receive(bytes.NewReader(copyWire[:len(copyWire)-1]), l); err == nil {
		t.Fatal("partial transfer")
	}
	if err := os.Truncate(paths[0], 65<<20); err != nil {
		t.Fatal(err)
	}
	if _, err := st.collect(paths[:1], defaults()); err == nil {
		t.Fatal("default total size")
	}
	if _, err := st.collect(paths, l); err != nil {
		t.Fatal("large selection should fit", err)
	}
	// Stream 33 files and more than 64 MiB through a pipe with a marked last byte.
	if !testing.Short() {
		last := int64(65<<20) - 1
		mark, err := os.OpenFile(paths[0], os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = mark.WriteAt([]byte{87}, last); err != nil {
			mark.Close()
			t.Fatal(err)
		}
		mark.Close()
		files, err := st.collect(paths, l)
		if err != nil {
			t.Fatal(err)
		}
		r, w := io.Pipe()
		go func() { w.CloseWithError(send(w, frame{clock: 2, outgoing: files}, st)) }()
		got, err := receive(r, l)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		defer got.incoming.discard()
		if len(got.incoming.paths) != 33 {
			t.Fatal("incomplete selection")
		}
		in, err := os.Open(got.incoming.paths[0])
		if err != nil {
			t.Fatal(err)
		}
		defer in.Close()
		var end [1]byte
		if _, err = in.ReadAt(end[:], last); err != nil || end[0] != 87 {
			t.Fatal("file truncated")
		}
	}
	l.MiB = 65
	if _, err := st.collect(paths, l); err == nil {
		t.Fatal("batch sum")
	}
}

func TestPinnedAndPairingAreSeparate(t *testing.T) {
	a, b := testID(t), testID(t)
	s, c := net.Pipe()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	defer s.Close()
	defer c.Close()
	go func() { tls.Server(s, a.config("", true)).HandshakeContext(ctx); s.Close() }()
	if err := tls.Client(c, b.config(a.id, false)).HandshakeContext(ctx); err == nil {
		t.Fatal("unapproved pairing negotiated as trusted session")
	}
}
