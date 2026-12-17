package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func testID(t *testing.T) identity {
	t.Helper()
	f := filepath.Join(t.TempDir(), "identity.key")
	id, err := loadIdentity(f, true)
	if err != nil {
		t.Fatal(err)
	}
	same, err := loadIdentity(f, false)
	if err != nil || id.id != same.id || !validID(id.id) {
		t.Fatal("identity changed")
	}
	return id
}

func testApp(t *testing.T, ctx context.Context) *app {
	t.Helper()
	d := t.TempDir()
	return &app{ctx: ctx, me: testID(t), path: filepath.Join(d, "peer.json"), prefs: preferences{Limits: defaults(), Folder: d}, views: make(chan display, 32), limitsChanged: make(chan struct{}, 1), pauseChanged: make(chan bool), notices: make(chan int, 2)}
}
func TestFraming(t *testing.T) {
	for _, f := range []frame{{}, {clock: 1, text: "한글\nline 2 🖥️"}} {
		var b bytes.Buffer
		if err := send(&b, f, nil); err != nil {
			t.Fatal(err)
		}
		g, err := receive(&b, defaults())
		if err != nil || !reflect.DeepEqual(g, f) {
			t.Fatal("round trip", err)
		}
	}
	for _, f := range []frame{{text: "no clock"}, {clock: 1, text: "bad\x00data"}, {clock: 1, text: strings.Repeat("x", maxText+1)}} {
		var b bytes.Buffer
		send(&b, f, nil)
		if _, err := receive(&b, defaults()); err == nil {
			t.Fatal("unsafe frame")
		}
	}
	// Check both limits before accepting an oversized, incomplete file record.
	var h [23]byte
	h[0] = 2
	h[8] = 1
	h[12] = 1
	h[14] = 1
	binary.BigEndian.PutUint64(h[15:], uint64(defaults().bytes())+1)
	if _, err := receive(bytes.NewReader(h[:]), defaults()); !errors.Is(err, errProtocol) {
		t.Fatal("oversize payload accepted")
	}
	h[12] = 33
	if _, err := receive(bytes.NewReader(h[:13]), defaults()); !errors.Is(err, errProtocol) {
		t.Fatal("count too high")
	}
}
func TestFilePolicy(t *testing.T) {
	for _, n := range []string{"../a", "..", "a/b", "a\\b", "NUL", "Com1.log", "a:stream", "CON .txt", "bad.", "\x00", ".env", "a\u202eb"} {
		if safeName(n) {
			t.Fatalf("allowed %q", n)
		}
	}
	root := t.TempDir()
	s, err := allowFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	outside := filepath.Join(t.TempDir(), "secret")
	if err = os.WriteFile(outside, []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.collect([]string{outside}, defaults()); err == nil {
		t.Fatal("escaped folder")
	}
	link := filepath.Join(root, "link")
	if os.Symlink(outside, link) == nil {
		if _, err = s.collect([]string{link}, defaults()); err == nil {
			t.Fatal("followed symlink")
		}
	}
	if _, err = fileSelection(gnomeFiles, "cut\nfile:///tmp/a"); err == nil {
		t.Fatal("cut")
	}
	if _, err = fileSelection(uris, "file://host/share/test"); err == nil {
		t.Fatal("nonlocal URI")
	}
	v := value{paths: []string{"/tmp/공백 파일.txt", "/tmp/b%#?.txt"}}
	for _, gnome := range []bool{true, false} {
		m, data := mimeData(v, gnome)
		got, err := fileSelection(m, data)
		if err != nil || !reflect.DeepEqual(v, got) {
			t.Fatal("uri conversion", err)
		}
	}
}

type fakeClip struct {
	mu     sync.Mutex
	v      value
	ready  chan struct{}
	writes chan value
	events chan<- struct{}
}

func simulate() *fakeClip {
	return &fakeClip{v: value{text: "pre-existing"}, ready: make(chan struct{}), writes: make(chan value, 8)}
}
func (b *fakeClip) Watch(ctx context.Context, out chan<- struct{}) error {
	b.mu.Lock()
	b.events = out
	select {
	case <-b.ready:
	default:
		close(b.ready)
	}
	b.mu.Unlock()
	<-ctx.Done()
	b.mu.Lock()
	if b.events == out {
		b.events = nil
	}
	b.mu.Unlock()
	return ctx.Err()
}
func (b *fakeClip) Read() (value, error) { b.mu.Lock(); defer b.mu.Unlock(); return b.v, nil }
func (b *fakeClip) copy(v value)         { b.mu.Lock(); defer b.mu.Unlock(); b.v = v; notify(b.events) }
func (b *fakeClip) Write(v value) error  { b.copy(v); b.writes <- v; return nil }
func (b *fakeClip) next(t *testing.T) value {
	t.Helper()
	select {
	case v := <-b.writes:
		return v
	case <-time.After(3 * time.Second):
		t.Fatal("copy timed out")
		return value{}
	}
}

func TestTieBreak(t *testing.T) {
	l, r := simulate(), simulate()
	l.copy(value{text: "A"})
	r.copy(value{text: "B"})
	a, b := state{remoteWinsTie: true}, state{}
	left, _ := a.local(l, defaults())
	right, _ := b.local(r, defaults())
	a.remote(l, right)
	b.remote(r, left)
	if l.v.text != "B" || r.v.text != "B" {
		t.Fatal("diverged")
	}
}
func TestRejectChangedKey(t *testing.T) {
	a, b, x := testID(t), testID(t), testID(t)
	if pairCode(a.id, b.id) != pairCode(b.id, a.id) {
		t.Fatal("pair codes differ")
	}
	for _, pins := range [][2]string{{x.id, a.id}, {b.id, x.id}} {
		server, client := net.Pipe()
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		done := make(chan error, 1)
		go func() {
			_, err := authenticate(ctx, server, a.config(pins[0], true), true)
			server.Close()
			done <- err
		}()
		_, err := authenticate(ctx, client, b.config(pins[1], false), false)
		client.Close()
		if err == nil || <-done == nil {
			t.Fatal("unexpected peer accepted")
		}
		cancel()
	}
}

// Independent loopback aliases emulate two PCs. A reserved port on either
// side forces the other end to be the only possible TCP listener.
func TestDuplex(t *testing.T) {
	for _, blocked := range []string{"neither", "first", "second"} {
		t.Run(blocked, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			endpoint := func(ip, which string) netip.AddrPort {
				l, err := net.Listen("tcp4", ip+":0")
				if err != nil {
					t.Fatal(err)
				}
				addr := l.Addr().(*net.TCPAddr).AddrPort()
				if blocked == which {
					t.Cleanup(func() { l.Close() })
				} else {
					l.Close()
				}
				return addr
			}
			u, v := endpoint("127.0.0.1", "first"), endpoint("127.0.0.2", "second")
			a, b := testID(t), testID(t)
			ca, cb := simulate(), simulate()
			dir := t.TempDir()
			fa, err := allowFiles(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer fa.close()
			fb, err := allowFiles(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer fb.close()
			ready := make(chan *tls.Conn, 1)
			go func() { c, _ := racePeer(ctx, u, v, a, b.id); ready <- c }()
			d, err := racePeer(ctx, v, u, b, a.id)
			if err != nil {
				t.Fatal(err)
			}
			defer d.NetConn().Close()
			c := <-ready
			if c == nil {
				t.Fatal("no connection")
			}
			defer c.NetConn().Close()
			if c.LocalAddr().String() != d.RemoteAddr().String() {
				t.Fatal("disagreed on connection")
			}
			done := make(chan error, 2)
			aa, ab := testApp(t, ctx), testApp(t, ctx)
			aa.prefs.Pin = b.id
			ab.prefs.Pin = a.id
			go func() { done <- syncSession(ctx, c, ca, fa, b.id > a.id, aa) }()
			go func() { done <- syncSession(ctx, d, cb, fb, a.id > b.id, ab) }()
			<-ca.ready
			<-cb.ready
			if err := aa.setLimits(limits{Count: 51, MiB: 110}); err != nil {
				t.Fatal(err)
			}
			until := time.Now().Add(2 * time.Second)
			for ab.settings().Limits.MiB != 110 && time.Now().Before(until) {
				time.Sleep(5 * time.Millisecond)
			}
			if ab.settings().Limits != aa.settings().Limits {
				t.Fatal("live limit sync")
			}
			if err := ab.setLimits(limits{Count: 12, MiB: 90}); err != nil {
				t.Fatal(err)
			}
			for aa.settings().Limits.MiB != 90 && time.Now().Before(until) {
				time.Sleep(5 * time.Millisecond)
			}
			if aa.settings().Limits != ab.settings().Limits {
				t.Fatal("reverse limit sync")
			}
			ca.copy(value{text: "first\r\n한글"})
			if cb.next(t).text != "first\n한글" {
				t.Fatal("text A to B")
			}
			cb.copy(value{text: "second 📄"})
			if ca.next(t).text != "second 📄" {
				t.Fatal("text B to A")
			}
			payload := bytes.Repeat([]byte{0, 1, 2, 255}, 256*1024)
			path := filepath.Join(dir, "한글 파일.bin")
			if err = os.WriteFile(path, payload, 0600); err != nil {
				t.Fatal(err)
			}
			for _, side := range [][2]*fakeClip{{ca, cb}, {cb, ca}} {
				side[0].copy(value{paths: []string{path}})
				got := side[1].next(t)
				if len(got.paths) != 1 || got.paths[0] == path || filepath.Base(got.paths[0]) != filepath.Base(path) {
					t.Fatal("bad staging")
				}
				b, err := os.ReadFile(got.paths[0])
				if err != nil || !bytes.Equal(payload, b) {
					t.Fatal("file contents")
				}
			}
			select {
			case <-ca.writes:
				t.Fatal("echo A")
			case <-cb.writes:
				t.Fatal("echo B")
			case <-time.After(80 * time.Millisecond):
			}
			for _, app := range []*app{aa, ab} {
				if len(app.notices) != 2 || <-app.notices != 0 || <-app.notices != 1 {
					t.Fatal("notifications missing or duplicated")
				}
			}
			cancel()
			<-done
			<-done
		})
	}
}
