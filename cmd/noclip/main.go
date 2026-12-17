package main

//go:generate go run github.com/josephspurrier/goversioninfo/cmd/goversioninfo -64 -arm=false -o ui_windows_amd64.syso versioninfo.json

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/ncruces/zenity"
)

const port = 47381

type preferences struct {
	IP, Pin, Folder string
	Paused, Muted   bool
	Limits          limits
}
type display struct {
	Status, Local, IP, Code string
	Paused, Muted           bool
	Sharing, PeerPaused     bool
	CanSendFolder           bool
	LimitTitle, PauseTitle  string
}
type app struct {
	ctx           context.Context
	cancel        context.CancelFunc
	me            identity
	path          string
	mu            sync.Mutex
	prefs         preferences
	clip          clipboard
	events        chan string
	views         chan display
	limitsChanged chan struct{}
	pauseChanged  chan bool
	sendFolder    chan struct{}
	pickFolder    folderPicker
	notices       chan int
	viewMu        sync.Mutex
	view          display
	confirm       func(context.Context, string, string, string) bool
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		zenity.Error("NoClip을 시작할 수 없습니다.\n"+err.Error(), zenity.Title("NoClip"))
	}
}
func run() error {
	if handled, err := launchDesktop(); handled {
		return err
	}
	key, err := keyPath()
	if err != nil {
		return err
	}
	me, err := loadIdentity(key, true)
	if err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	a := &app{ctx: ctx, cancel: cancel, me: me, path: filepath.Join(filepath.Dir(key), "peer.json"), events: make(chan string, 8), views: make(chan display, 16), limitsChanged: make(chan struct{}, 1), notices: make(chan int, 1), confirm: confirmRequest}
	a.pauseChanged = make(chan bool)
	a.sendFolder = make(chan struct{})
	a.pickFolder = chooseFolder
	a.prefs.Folder = home
	a.prefs.Limits = defaults()
	if b, err := os.ReadFile(a.path); err == nil {
		if json.Unmarshal(b, &a.prefs) != nil || !a.prefs.Limits.valid() || (a.prefs.IP != "" && !acceptable(a.prefs.IP)) || (a.prefs.Pin != "" && !validID(a.prefs.Pin)) {
			return errors.New("peer.json 설정을 확인하세요")
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if a.prefs.Pin == "" {
		a.prefs.IP = ""
	} // pending requests never resume after a restart
	if len(os.Args) == 2 && os.Args[1] == "--gnome" {
		return a.gnome()
	}
	if len(os.Args) != 1 {
		return errors.New("기본 실행 또는 GNOME 확장에서 시작하세요")
	}
	a.clip, err = systemClipboard()
	if err != nil {
		return err
	}
	go a.noticeLoop(desktopNotice)
	return a.tray()
}
func acceptable(s string) bool {
	ip, err := netip.ParseAddr(s)
	return err == nil && ip.Is4() && (ip.IsPrivate() || netip.MustParsePrefix("100.64.0.0/10").Contains(ip))
}
func localAddresses() string {
	var list []string
	addresses, _ := net.InterfaceAddrs()
	for _, addr := range addresses {
		prefix, err := netip.ParsePrefix(addr.String())
		if err == nil && acceptable(prefix.Addr().String()) {
			list = append(list, prefix.Addr().String())
		}
	}
	return strings.Join(list, ", ")
}
func (a *app) settings() preferences { a.mu.Lock(); defer a.mu.Unlock(); return a.prefs }
func (a *app) change(edit func(*preferences)) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	p := a.prefs
	edit(&p)
	if p == a.prefs {
		return nil
	}
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(a.path), "prefs-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if err = os.Rename(f.Name(), a.path); err != nil {
		return err
	}
	a.prefs = p
	return nil
}
func pairCode(first, second string) string {
	if first > second {
		first, second = second, first
	}
	hash := sha256.Sum256([]byte(first + second))
	return fmt.Sprintf("%X-%X", hash[:3], hash[3:6])
}

func (a *app) show(message string) { a.displayStatus(message, "") }
func (a *app) displayStatus(message, code string) {
	a.publish(display{Status: message, Code: code})
}

func (a *app) currentView() display {
	a.viewMu.Lock()
	defer a.viewMu.Unlock()
	return a.view
}

// Connection state is independent of the text shown for an individual copy.
func (a *app) publish(next display) {
	a.viewMu.Lock()
	defer a.viewMu.Unlock()
	p := a.settings()
	if next.Status != "" || next.PeerPaused {
		if p.Pin != "" {
			next.Code = pairCode(a.me.id, p.Pin)
		}
		next.Local = localAddresses()
		a.view = next
	}
	a.view.IP, a.view.Paused, a.view.Muted = p.IP, p.Paused, p.Muted
	a.view.LimitTitle = p.Limits.label()
	a.view.Sharing = a.view.Sharing && !p.Paused && !a.view.PeerPaused
	a.view.CanSendFolder = a.view.CanSendFolder && a.view.Sharing
	switch {
	case p.Paused && a.view.PeerPaused:
		a.view.Status = "양쪽 PC에서 공유 일시 중지됨"
		a.view.PauseTitle = "이 PC의 일시 중지 해제"
	case p.Paused:
		a.view.Status = "공유 일시 중지됨"
		a.view.PauseTitle = "공유 다시 시작"
	case a.view.PeerPaused:
		a.view.Status = "상대 PC에서 공유 일시 중지됨"
		a.view.PauseTitle = "이 PC에서도 일시 중지"
	default:
		a.view.PauseTitle = "공유 일시 중지"
	}
	select {
	case a.views <- a.view:
	case <-a.ctx.Done():
	}
}
func (a *app) control() {
	var stop context.CancelFunc
	var done chan struct{}
	halt := func() {
		if stop != nil {
			stop()
			<-done
			stop = nil
		}
	}
	defer halt()
	start := func() {
		p := a.settings()
		if p.Paused && p.Pin == "" {
			a.show("공유 일시 중지됨")
			return
		}
		ctx, cancel := context.WithCancel(a.ctx)
		stop = cancel
		done = make(chan struct{})
		go func() { defer close(done); a.network(ctx, p) }()
	}
	start()
	for {
		select {
		case <-a.ctx.Done():
			return
		case action := <-a.events:
			p := a.settings()
			var input string
			var err error
			title := zenity.Title("NoClip")
			switch action {
			case "ip":
				prompt := "연결할 PC의 IP 주소를 입력하세요."
				if runtime.GOOS != "windows" {
					prompt = "연결할 PC의 IP 주소를 입력하세요.\n상대가 승인하면 복사하는 텍스트와 파일이 양쪽에 공유됩니다.\n비밀번호 등 민감한 내용도 전송될 수 있습니다.\n보낼 파일 폴더  " + p.Folder
				}
				input, err = zenity.Entry(prompt, title, zenity.EntryText(p.IP), zenity.OKLabel("연결 요청"), zenity.CancelLabel("취소"), zenity.Context(a.ctx))
				if err != nil {
					continue
				}
				input = strings.TrimSpace(input)
				if !acceptable(input) || strings.Contains(", "+localAddresses()+", ", ", "+input+", ") {
					zenity.Error("상대 PC의 ‘내 IP’에 표시된 주소를 입력하세요.", title)
					continue
				}
			case "sendFolder":
				if a.currentView().CanSendFolder {
					select {
					case a.sendFolder <- struct{}{}:
					case <-a.ctx.Done():
						return
					case <-time.After(time.Second):
						zenity.Info("현재 전송이 끝난 후 다시 시도하세요.", title, zenity.Context(a.ctx))
					}
				}
				continue
			case "folder":
				input, err = zenity.SelectFile(zenity.Title("NoClip 클립보드로 보낼 파일의 범위 선택"), zenity.Directory(), zenity.Filename(p.Folder), zenity.Context(a.ctx))
				if err != nil {
					continue
				}
				check, e := allowFiles(input)
				if e != nil || check == nil {
					zenity.Error("로컬 하위 폴더를 선택하세요.", title)
					continue
				}
				check.close()
			case "mute":
				if a.change(func(q *preferences) { q.Muted = !q.Muted }) != nil {
					zenity.Error("알림 설정을 저장할 수 없습니다.", title)
				}
				a.show("")
				continue
			case "limits":
				if next, ok := editLimits(a.ctx, p.Limits); ok {
					if err := a.setLimits(next); err != nil {
						zenity.Error("전송 한도를 저장할 수 없습니다.", title)
					}
				}
				continue
			case "pause":
				if err := a.change(func(q *preferences) { q.Paused = !q.Paused }); err != nil {
					halt()
					a.show("설정을 저장하지 못해 공유를 중지했습니다")
					continue
				}
				if !p.Paused {
					a.show("")
				}
				// If a large transfer blocks the writer, close the connection
				// promptly and announce our state during the next handshake.
				if p.Pin != "" && a.signalPause(!p.Paused) {
					continue
				}
				halt()
				start()
				continue
			case "forget":
			case "quit":
				a.cancel()
				return
			default:
				continue
			}
			halt()
			err = a.change(func(q *preferences) {
				switch action {
				case "ip":
					if q.IP != input {
						q.Pin = ""
					}
					q.IP = input
					q.Paused = false
				case "folder":
					q.Folder = input
				case "forget":
					q.IP = ""
					q.Pin = ""
					q.Paused = false
				}
			})
			if err != nil {
				a.show("설정을 저장하지 못해 공유를 중지했습니다")
				continue
			}
			start()
		}
	}
}

func (a *app) network(ctx context.Context, p preferences) {
	store, err := allowFiles(p.Folder)
	if err != nil || store == nil {
		a.show("공유 폴더를 확인하세요")
		return
	}
	defer store.close()
	for ctx.Err() == nil {
		var c *tls.Conn
		if p.IP == "" {
			a.show("연결 요청 대기 중")
			c, err = a.waitIncoming(ctx)
		} else {
			if p.Pin == "" {
				a.show("상대 PC에 연결하는 중")
			} else {
				a.show("다시 연결하는 중")
			}
			c, err = openPeer(ctx, p.IP, a.me, p.Pin)
		}
		if err == nil {
			err = a.session(ctx, c, &p, store)
			if errors.Is(err, errLegacyPaused) {
				a.show("공유 일시 중지됨")
				return
			}
			if errors.Is(err, errWatch) {
				a.show("클립보드 접근 권한을 확인하세요")
				return
			}
		}
		if ctx.Err() != nil {
			return
		}
		wait := 1300 * time.Millisecond
		if errors.Is(err, errDenied) || errors.Is(err, errPairFailed) {
			outgoing := p.IP != ""
			if p.Pin == "" && p.IP != "" {
				if e := a.change(func(q *preferences) { q.IP = "" }); e != nil {
					a.show("설정을 저장하지 못했습니다")
					return
				}
				p.IP = ""
			}
			if errors.Is(err, errDenied) {
				if outgoing {
					a.show("상대 PC에서 요청을 거절했습니다")
				} else {
					a.show("연결 요청을 거절했습니다")
				}
			} else {
				a.show("연결 요청이 취소되었거나 만료되었습니다")
			}
			wait = 5 * time.Second
		} else if err != nil && !errors.Is(err, io.EOF) {
			if p.IP == "" {
				a.show("연결을 기다릴 수 없습니다. 네트워크를 확인하세요")
			} else {
				a.show("양쪽의 앱 버전과 IP, 방화벽을 확인하세요")
			}
		}
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return
		}
	}
}

// Resolve the outbound interface without sending discovery packets.
func openPeer(ctx context.Context, target string, me identity, pin string) (*tls.Conn, error) {
	if !acceptable(target) {
		return nil, errProtocol
	}
	ip := netip.MustParseAddr(target)
	dst := netip.AddrPortFrom(ip, port)
	route, err := net.DialUDP("udp4", nil, net.UDPAddrFromAddrPort(dst))
	if err != nil {
		return nil, err
	}
	local := route.LocalAddr().(*net.UDPAddr).AddrPort().Addr().Unmap()
	route.Close()
	if !acceptable(local.String()) || local == ip {
		return nil, errProtocol
	}
	return racePeer(ctx, netip.AddrPortFrom(local, port), dst, me, pin)
}

// Both peers listen and dial. The lower IP selects one authenticated
// connection by sending a commit byte. The higher IP waits for that byte,
// so the peers agree even if two TCP handshakes finish at the same time.
func racePeer(parent context.Context, local, peer netip.AddrPort, me identity, pin string) (*tls.Conn, error) {
	ctx, cancel := context.WithTimeout(parent, 9*time.Second)
	defer cancel()
	candidates := make(chan *tls.Conn)
	lead := local.Addr().Less(peer.Addr())
	offer := func(raw net.Conn, server bool) bool {
		stop := context.AfterFunc(ctx, func() { raw.Close() })
		c, err := authenticate(ctx, raw, me.config(pin, server), server)
		if err == nil && !lead {
			c.SetReadDeadline(time.Now().Add(5 * time.Second))
			var ack [1]byte
			if _, err = io.ReadFull(c, ack[:]); err == nil && ack[0] != 2 {
				err = errProtocol
			}
		}
		if !stop() || err != nil {
			raw.Close()
			return false
		}
		select {
		case candidates <- c:
			return true
		case <-ctx.Done():
			raw.Close()
			return false
		}
	}
	ln, err := net.ListenTCP("tcp4", net.TCPAddrFromAddrPort(local))
	if err == nil {
		defer ln.Close()
		go func() {
			for {
				raw, err := ln.AcceptTCP()
				if err != nil {
					return
				}
				if raw.RemoteAddr().(*net.TCPAddr).AddrPort().Addr().Unmap() != peer.Addr() {
					raw.Close()
					continue
				}
				if offer(raw, true) {
					return
				}
			}
		}()
	}
	go func() {
		d := net.Dialer{Timeout: 2 * time.Second, LocalAddr: &net.TCPAddr{IP: local.Addr().AsSlice()}}
		for ctx.Err() == nil {
			raw, err := d.DialContext(ctx, "tcp4", peer.String())
			if err == nil && offer(raw, false) {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(1200 * time.Millisecond):
			}
		}
	}()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case c := <-candidates:
		if lead {
			c.SetWriteDeadline(time.Now().Add(2 * time.Second))
			if _, err := c.Write([]byte{2}); err != nil {
				c.NetConn().Close()
				return nil, err
			}
		}
		if err := c.SetDeadline(time.Time{}); err != nil {
			c.NetConn().Close()
			return nil, err
		}
		return c, nil
	}
}
func (a *app) session(ctx context.Context, c *tls.Conn, p *preferences, store *storage) error {
	raw := c.NetConn()
	defer raw.Close()
	stop := context.AfterFunc(ctx, func() { raw.Close() })
	defer stop()
	remote := fingerprint(c.ConnectionState().PeerCertificates[0].PublicKey.(ed25519.PublicKey))
	if p.Pin == "" {
		remoteIP := c.RemoteAddr().(*net.TCPAddr).AddrPort().Addr().Unmap().String()
		server := c.LocalAddr().(*net.TCPAddr).Port == port
		if err := a.enroll(ctx, c, server, remoteIP, remote, p); err != nil {
			return err
		}
	}
	if remote != p.Pin || !validID(p.Pin) {
		return errProtocol
	}
	if err := a.exchangeLimits(c, remote > a.me.id); err != nil {
		return err
	}
	return syncSession(ctx, c, a.clip, store, remote > a.me.id, a)
}
func authenticate(ctx context.Context, raw net.Conn, cfg *tls.Config, server bool) (*tls.Conn, error) {
	var c *tls.Conn
	if server {
		c = tls.Server(raw, cfg)
	} else {
		c = tls.Client(raw, cfg)
	}
	if err := c.SetDeadline(time.Now().Add(6 * time.Second)); err != nil {
		return nil, err
	}
	if err := c.HandshakeContext(ctx); err != nil {
		return nil, err
	}
	// In TLS 1.3 the client handshake may complete before the server checks
	// the client's certificate. Wait for the server's explicit acceptance.
	if server {
		if _, err := c.Write([]byte{1}); err != nil {
			return nil, err
		}
	} else {
		var ack [1]byte
		if _, err := io.ReadFull(c, ack[:]); err != nil {
			return nil, err
		}
		if ack[0] != 1 {
			return nil, errProtocol
		}
	}
	return c, c.SetDeadline(time.Time{})
}
