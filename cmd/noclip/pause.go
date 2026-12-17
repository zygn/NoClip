package main

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"time"
)

const (
	pauseOn byte = 4 + iota
	pauseOff
	pauseAck
)

var errLegacyPaused = errors.New("paused without peer control support")
var errPauseTimeout = errors.New("pause acknowledgement timed out")

func supportsPause(c net.Conn) bool {
	conn, ok := c.(*tls.Conn)
	if !ok {
		return false
	}
	switch conn.ConnectionState().NegotiatedProtocol {
	case protocol + pauseSupport, pairingProtocol + pauseSupport, protocol + folderSupport, pairingProtocol + folderSupport:
		return true
	}
	return false
}

// The unbuffered signal cannot escape the current session. Interrupt blocked
// transfers or older peers by falling back to the ordinary reconnect path.
func (a *app) signalPause(paused bool) bool {
	select {
	case a.pauseChanged <- paused:
		return true
	case <-time.After(200 * time.Millisecond):
	case <-a.ctx.Done():
	}
	return false
}

func pauseByte(paused bool) byte {
	if paused {
		return pauseOn
	}
	return pauseOff
}

func writeControl(c net.Conn, kind byte) error {
	if err := c.SetWriteDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return err
	}
	_, err := c.Write([]byte{kind})
	if err != nil {
		return err
	}
	return c.SetWriteDeadline(time.Time{})
}

// Exchange local intent on every authenticated connection, before either
// side can subscribe to clipboard changes. Never persist the peer's choice.
func exchangePause(c net.Conn, local, first bool) (bool, error) {
	if err := c.SetDeadline(time.Now().Add(6 * time.Second)); err != nil {
		return false, err
	}
	defer c.SetDeadline(time.Time{})
	if first {
		if err := writeControl(c, pauseByte(local)); err != nil {
			return false, err
		}
	}
	var b [1]byte
	if _, err := io.ReadFull(c, b[:]); err != nil {
		return false, err
	}
	if b[0] != pauseOn && b[0] != pauseOff {
		return false, errProtocol
	}
	if !first {
		if err := writeControl(c, pauseByte(local)); err != nil {
			return false, err
		}
	}
	return b[0] == pauseOn, nil
}

// Each resume starts with a fresh event queue. A clipboard notification from
// before or during the pause must not trigger a read after resumption.
type clipWatch struct {
	changes <-chan struct{}
	failed  <-chan error
	cancel  context.CancelFunc
}

func (w *clipWatch) start(parent context.Context, clip clipboard) {
	if w.cancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(parent)
	changes := make(chan struct{}, 1)
	done := make(chan error, 1)
	w.changes, w.failed, w.cancel = changes, done, cancel
	go func() { defer close(done); done <- clip.Watch(ctx, changes) }()
}

func (w *clipWatch) stop() {
	if w.cancel == nil {
		return
	}
	w.cancel()
	<-w.failed
	*w = clipWatch{}
}
