package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"

	"github.com/ncruces/zenity"
)

var errDenied = errors.New("request rejected")
var errPairFailed = errors.New("pairing interrupted")

func confirmRequest(ctx context.Context, ip, code, folder string) bool {
	msg := fmt.Sprintf("%s에서 클립보드 공유를 요청했습니다.\n\n상대 PC에 표시된 코드와 같은지 확인하세요.\n확인 코드  %s\n\n승인하면 양쪽에서 복사한 텍스트와 파일이 공유됩니다.\n비밀번호도 전송될 수 있습니다.\n보낼 파일 폴더  %s", ip, code, folder)
	return zenity.Question(msg, zenity.Title("NoClip 연결 요청"), zenity.OKLabel("확인"), zenity.CancelLabel("거절"), zenity.DefaultCancel(), zenity.Context(ctx)) == nil && ctx.Err() == nil
}

// Listen only on current private interfaces. Refresh them after address changes.
// A public interface, a local loopback client or a non-NoClip TLS session
// must not cause any dialog. Pausing closes all listeners.
func (a *app) waitIncoming(ctx context.Context) (*tls.Conn, error) {
	listeners := map[string]*net.TCPListener{}
	defer func() {
		for _, l := range listeners {
			l.Close()
		}
	}()
	sub, cancel := context.WithCancel(ctx)
	defer cancel()
	incoming := make(chan *net.TCPConn)
	refresh := func() {
		present := map[string]bool{}
		for _, s := range strings.Split(localAddresses(), ", ") {
			if !acceptable(s) {
				continue
			}
			present[s] = true
			if listeners[s] != nil {
				continue
			}
			l, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.ParseIP(s), Port: port})
			if err != nil {
				continue
			}
			listeners[s] = l
			go func() {
				for {
					c, err := l.AcceptTCP()
					if err != nil {
						return
					}
					remote := c.RemoteAddr().(*net.TCPAddr).AddrPort().Addr().Unmap().String()
					if !acceptable(remote) || remote == s {
						c.Close()
						continue
					}
					select {
					case incoming <- c:
					case <-sub.Done():
						c.Close()
						return
					}
				}
			}()
		}
		for ip, l := range listeners {
			if !present[ip] {
				l.Close()
				delete(listeners, ip)
			}
		}
	}
	refresh()
	if len(listeners) == 0 {
		return nil, errors.New("no eligible listener")
	}
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ticker.C:
			refresh()
		case raw := <-incoming:
			if listeners[raw.RemoteAddr().(*net.TCPAddr).AddrPort().Addr().Unmap().String()] != nil {
				raw.Close()
				continue
			}
			c, err := a.acceptRequest(ctx, raw)
			if err == nil {
				return c, nil
			}
			raw.Close()
		}
	}
}

func (a *app) acceptRequest(ctx context.Context, raw net.Conn) (*tls.Conn, error) {
	stop := context.AfterFunc(ctx, func() { raw.Close() })
	defer stop()
	c, err := authenticate(ctx, raw, a.me.config("", true), true)
	if err != nil {
		return nil, err
	}
	local := raw.LocalAddr().(*net.TCPAddr).AddrPort().Addr().Unmap()
	peer := raw.RemoteAddr().(*net.TCPAddr).AddrPort().Addr().Unmap()
	// Mirror racePeer's commitment on an incoming-only connection.
	c.SetDeadline(time.Now().Add(5 * time.Second))
	if local.Less(peer) {
		_, err = c.Write([]byte{2})
	} else {
		err = expect(c, 2)
	}
	if err != nil {
		return nil, err
	}
	return c, c.SetDeadline(time.Time{})
}

func expect(r io.Reader, want byte) error {
	var b [1]byte
	if _, err := io.ReadFull(r, b[:]); err != nil {
		return err
	}
	if b[0] != want {
		return errProtocol
	}
	return nil
}

// A request contains no clipboard data. The responder must explicitly allow
// the TLS identity, and the requester must still be present to confirm it.
func (a *app) enroll(parent context.Context, c *tls.Conn, server bool, ip, peer string, p *preferences) error {
	proto := c.ConnectionState().NegotiatedProtocol
	if !matchesProtocol(proto, pairingProtocol) || !validID(peer) || p.Pin != "" || (p.IP != "" && p.IP != ip) {
		return errProtocol
	}
	ctx, cancel := context.WithTimeout(parent, 65*time.Second)
	defer cancel()
	code := pairCode(a.me.id, peer)
	persist := func() error {
		if ctx.Err() != nil {
			return errPairFailed
		}
		err := a.change(func(q *preferences) { q.IP = ip; q.Pin = peer })
		if err == nil {
			p.IP = ip
			p.Pin = peer
		}
		return err
	}
	c.SetDeadline(time.Now().Add(65 * time.Second))
	defer c.SetDeadline(time.Time{})
	if server {
		c.SetReadDeadline(time.Now().Add(4 * time.Second))
		if expect(c, 'P') != nil {
			return errPairFailed
		}
		c.SetReadDeadline(time.Now().Add(64 * time.Second))
		a.displayStatus("연결 요청 확인 중", code)
		prompt, closePrompt := context.WithTimeout(ctx, 60*time.Second)
		defer closePrompt()
		// If the requester leaves while the dialog is open, dismiss it.
		ack := make(chan error, 1)
		go func() { err := expect(c, 'C'); ack <- err; closePrompt() }()
		ok := a.confirm(prompt, ip, code, p.Folder)
		if prompt.Err() != nil || ctx.Err() != nil {
			c.Write([]byte{'T'})
			return errPairFailed
		}
		closePrompt()
		if !ok {
			c.Write([]byte{'N'})
			return errDenied
		}
		if _, err := c.Write([]byte{'Y'}); err != nil {
			return errPairFailed
		}
		c.SetReadDeadline(time.Now().Add(5 * time.Second))
		if err := <-ack; err != nil {
			return errPairFailed
		}
		if err := persist(); err != nil {
			return err
		}
		if _, err := c.Write([]byte{'K'}); err != nil {
			return err
		}
		return nil
	}
	a.displayStatus("상대 PC의 승인 대기 중", code)
	if _, err := c.Write([]byte{'P'}); err != nil {
		return errPairFailed
	}
	var result [1]byte
	if _, err := io.ReadFull(c, result[:]); err != nil {
		return errPairFailed
	}
	if result[0] == 'N' {
		return errDenied
	}
	if result[0] != 'Y' {
		return errPairFailed
	}
	if _, err := c.Write([]byte{'C'}); err != nil {
		return errPairFailed
	}
	if expect(c, 'K') != nil {
		return errPairFailed
	}
	return persist()
}
