package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

const maxText = 64 * 1024

var errSkip = errors.New("unsupported or empty clipboard")
var errProtocol = errors.New("invalid peer frame")
var errWatch = errors.New("automatic clipboard monitoring unavailable")

// Watch sends only notifications. All actual clipboard I/O is serialized in
// the session loop so an old notification cannot replay a stale text value.
type clipboard interface {
	Read() (value, error)
	Write(value) error
	Watch(context.Context, chan<- struct{}) error
}

func notify(ch chan<- struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	} // coalesce consecutive updates
}

func normalize(s string) (string, error) {
	if len(s) == 0 || len(s) > 2*maxText || !utf8.ValidString(s) || strings.ContainsRune(s, 0) {
		return "", errSkip
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if len(s) > maxText {
		return "", errSkip
	}
	return s, nil
}

// All wire fields are big endian. Kind 3 is reserved for settings changes.
// Only peers negotiating pause support may send the single-byte controls.
type frame struct {
	control  byte
	folder   *folderMessage
	clock    uint64
	text     string
	outgoing []outgoingFile
	incoming *batch
}

var errFiles = errors.New("file selection excluded")
var errSize = errors.New("file size limit exceeded")
var errCount = errors.New("file count limit exceeded")

func send(w io.Writer, f frame, s *storage) error {
	b := bufio.NewWriterSize(w, 64<<10)
	var h [13]byte
	binary.BigEndian.PutUint64(h[1:], f.clock)
	if len(f.outgoing) > 0 {
		h[0] = 2
		binary.BigEndian.PutUint32(h[9:], uint32(len(f.outgoing)))
		b.Write(h[:])
		for _, item := range f.outgoing {
			binary.BigEndian.PutUint16(h[:], uint16(len(item.name)))
			binary.BigEndian.PutUint64(h[2:], uint64(item.info.Size()))
			b.Write(h[:10])
			b.WriteString(item.name)
			if err := s.writeFile(b, item); err != nil {
				return err
			}
		}
	} else {
		if f.clock > 0 {
			h[0] = 1
		}
		binary.BigEndian.PutUint32(h[9:], uint32(len(f.text)))
		b.Write(h[:])
		b.WriteString(f.text)
	}
	return b.Flush()
}

func receive(r io.Reader, l limits) (frame, error) {
	var h [13]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return frame{}, err
	}
	n := binary.BigEndian.Uint32(h[9:])
	clock := binary.BigEndian.Uint64(h[1:])
	if h[0] == 0 && n == 0 && clock == 0 {
		return frame{}, nil
	}
	if n == 0 || clock == 0 || clock >= 1<<63 {
		return frame{}, errProtocol
	}
	if h[0] == 1 && n <= maxText {
		b := make([]byte, n)
		if _, err := io.ReadFull(r, b); err != nil {
			return frame{}, err
		}
		text, err := normalize(string(b))
		if err != nil {
			return frame{}, errProtocol
		}
		return frame{clock: clock, text: text}, nil
	}
	if h[0] != 2 || n > uint32(l.Count) {
		return frame{}, errProtocol
	}
	dir, err := os.MkdirTemp("", "noclip-")
	if err != nil {
		return frame{}, err
	}
	b := &batch{dir: dir}
	ok := false
	defer func() {
		if !ok {
			b.discard()
		}
	}()
	seen := map[string]bool{}
	left := uint64(l.bytes())
	for range n {
		if _, err := io.ReadFull(r, h[:10]); err != nil {
			return frame{}, err
		}
		nl, size := binary.BigEndian.Uint16(h[:]), binary.BigEndian.Uint64(h[2:])
		if nl == 0 || nl > maxName || size > left {
			return frame{}, errProtocol
		}
		name := make([]byte, nl)
		if _, err := io.ReadFull(r, name); err != nil {
			return frame{}, err
		}
		lower := strings.ToLower(string(name))
		if !safeName(string(name)) || seen[lower] {
			return frame{}, errProtocol
		}
		seen[lower] = true
		if err := b.receiveFile(r, string(name), int64(size)); err != nil {
			return frame{}, err
		}
		left -= size
	}
	ok = true
	return frame{clock: clock, incoming: b}, nil
}

type state struct {
	clock         uint64
	last          [sha256.Size]byte
	remoteWinsTie bool
	files         *storage
}

func (s *state) local(clip clipboard, l limits) (frame, error) {
	v, err := clip.Read()
	if err != nil {
		return frame{}, err
	}
	if len(v.paths) == 0 {
		v.text, err = normalize(v.text)
		if err != nil {
			return frame{}, err
		}
	}
	if v.digest() == s.last {
		return frame{}, nil
	}
	f := frame{text: v.text}
	if len(v.paths) > 0 {
		f.outgoing, err = s.files.collect(v.paths, l)
		if err != nil {
			if err == errSize || err == errCount {
				return frame{}, err
			}
			return frame{}, errFiles
		}
	}
	// Only suppress our own writes. A user may re-copy a modified file.
	s.last = [sha256.Size]byte{}
	s.clock++
	f.clock = s.clock
	return f, nil
}

func (s *state) remote(clip clipboard, f frame) (bool, error) {
	defer f.incoming.discard()
	if f.clock < s.clock || (f.clock == s.clock && !s.remoteWinsTie) {
		return false, nil
	}
	v := value{text: f.text}
	if f.incoming != nil {
		v.paths = f.incoming.paths
	}
	if err := clip.Write(v); err != nil {
		return false, err
	}
	if f.incoming != nil {
		s.files.keep(f.incoming)
	}
	s.clock = f.clock
	s.last = v.digest()
	return true, nil
}

// Deadlines measure inactivity rather than total transfer time.
type activeReader struct{ net.Conn }

func (r activeReader) Read(b []byte) (int, error) {
	r.SetReadDeadline(time.Now().Add(100 * time.Second))
	return r.Conn.Read(b)
}

type activeWriter struct{ net.Conn }

func (w activeWriter) Write(b []byte) (int, error) {
	w.SetWriteDeadline(time.Now().Add(90 * time.Second))
	return w.Conn.Write(b)
}

func readLoop(ctx context.Context, c net.Conn, in chan<- frame, a *app, controls, peerPaused bool, approved <-chan folderTarget) error {
	var prev uint64
	r := bufio.NewReaderSize(activeReader{c}, 64<<10)
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		tag, err := r.Peek(1)
		if err != nil {
			return err
		}
		if approved != nil && tag[0] >= folderOffer && tag[0] <= folderFailed {
			kind := tag[0]
			r.Discard(1)
			if kind == folderData && peerPaused {
				return errProtocol
			}
			f, err := readFolderFrame(r, kind, approved, a)
			if err != nil {
				return err
			}
			select {
			case in <- f:
			case <-ctx.Done():
				f.incoming.discard()
				return ctx.Err()
			}
			continue
		}
		if controls && (tag[0] == pauseOn || tag[0] == pauseOff || tag[0] == pauseAck) {
			control := frame{control: tag[0]}
			if control.control != pauseAck {
				peerPaused = control.control == pauseOn
			}
			r.Discard(1)
			select {
			case in <- control:
			case <-ctx.Done():
				return ctx.Err()
			}
			continue
		}
		if tag[0] == 3 {
			r.Discard(1)
			l, err := readLimits(r)
			if err != nil {
				return err
			}
			if err = a.mergeLimits(l); err != nil {
				return err
			}
			continue
		}
		p := a.settings()
		if (tag[0] == 1 || tag[0] == 2) && (peerPaused || p.Paused) {
			// Reject a new payload before it can create any temporary files.
			return errProtocol
		}
		f, err := receive(r, p.Limits)
		if err != nil {
			return err
		}
		if f.clock == 0 {
			continue
		}
		if f.clock <= prev {
			f.incoming.discard()
			return errProtocol
		}
		prev = f.clock
		select {
		case in <- f:
		case <-ctx.Done():
			f.incoming.discard()
			return ctx.Err()
		}
	}
}

func syncSession(parent context.Context, c net.Conn, clip clipboard, files *storage, peerWins bool, a *app) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	localPaused := a.settings().Paused
	controls := supportsPause(c)
	var peerPaused bool
	var toggles <-chan bool
	if controls {
		var err error
		peerPaused, err = exchangePause(c, localPaused, peerWins)
		if err != nil {
			return err
		}
		toggles = a.pauseChanged
	} else if localPaused {
		return errLegacyPaused
	}
	defer a.show("연결 끊김")
	var approved chan folderTarget
	if supportsFolders(c) {
		approved = make(chan folderTarget, 1)
	}
	folders := folderSession{enabled: approved != nil, approved: approved}
	defer folders.reset()
	status := func(message string) {
		if folders.progress != "" {
			message = folders.progress
		}
		a.publish(display{Status: message, Sharing: true, CanSendFolder: folders.enabled && folders.cancel == nil})
	}
	incoming := make(chan frame)
	readFailed := make(chan error, 1)
	go func(paused bool) { readFailed <- readLoop(ctx, c, incoming, a, controls, paused, approved) }(peerPaused)
	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	s := state{remoteWinsTie: peerWins, files: files}
	w := activeWriter{c}
	var watch clipWatch
	defer watch.stop()
	var waiting int
	var ackTimeout <-chan time.Time
	refresh := func() {
		if localPaused || peerPaused || waiting != 0 {
			folders.reset()
			watch.stop()
			files.clearBatches()
			s.last = [sha256.Size]byte{}
			if peerPaused {
				a.publish(display{PeerPaused: true})
			} else if localPaused {
				a.show("공유 일시 중지됨")
			} else {
				a.show("공유 다시 시작 중")
			}
		} else {
			watch.start(ctx, clip)
			status("공유 중")
		}
	}
	refresh()
	for {
		var f frame
		var err error
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-watch.failed:
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("%w: %v", errWatch, err)
		case err := <-readFailed:
			return err
		case <-ackTimeout:
			// A busy peer may still be writing a file. Abort and renegotiate
			// the pause before accepting any clipboard data on a fresh link.
			return errPauseTimeout
		case localPaused = <-toggles:
			if localPaused {
				waiting++
				if waiting == 1 {
					ackTimeout = time.After(2 * time.Second)
				}
				refresh()
			}
			if err := writeControl(c, pauseByte(localPaused)); err != nil {
				return err
			}
			if !localPaused {
				refresh()
			}
			continue
		case <-a.sendFolder:
			if folders.enabled && folders.cancel == nil && watch.changes != nil && !a.settings().Paused && a.pickFolder != nil {
				folders.pick(ctx, a, nil)
				status(folders.progress)
			}
			continue
		case choice := <-folders.choice:
			if a.settings().Paused {
				folders.reset()
				continue
			}
			message, err := folders.selected(w, choice, a)
			if err != nil {
				return err
			}
			status(message)
			continue
		case <-a.limitsChanged:
			if err := writeLimits(w, a.settings().Limits); err != nil {
				return err
			}
			continue
		case update := <-incoming:
			if update.folder != nil {
				active := watch.changes != nil && !a.settings().Paused
				message, err := folders.handle(ctx, a, w, update, active, status)
				if err != nil {
					return err
				}
				if active && message != "" {
					status(message)
				}
				continue
			}
			if update.control != 0 {
				notifyPause := update.control == pauseOn && !peerPaused && !localPaused
				switch update.control {
				case pauseAck:
					if waiting == 0 {
						return errProtocol
					}
					waiting--
					if waiting == 0 {
						ackTimeout = nil
					}
				case pauseOn, pauseOff:
					peerPaused = update.control == pauseOn
				}
				refresh()
				if notifyPause {
					a.received(peerPauseNotice)
				}
				if update.control == pauseOn {
					if err := writeControl(c, pauseAck); err != nil {
						return err
					}
				}
				continue
			}
			if watch.changes == nil || a.settings().Paused {
				update.incoming.discard()
				continue
			}
			applied, err := s.remote(clip, update)
			if err != nil {
				status("수신하지 못했습니다. 클립보드와 저장 공간을 확인하세요")
			} else if applied {
				count := 0
				if update.incoming != nil {
					count = len(update.incoming.paths)
					status(fmt.Sprintf("파일 %d개 붙여넣기 가능", count))
				} else {
					status("공유 중")
				}
				a.received(count)
			}
			continue
		case <-ping.C:
		case <-watch.changes:
			if a.settings().Paused {
				continue
			}
			l := a.settings().Limits
			f, err = s.local(clip, l)
			if err == nil && f.clock == 0 {
				continue
			}
			if err == errSize {
				status(fmt.Sprintf("총용량이 %d MiB를 초과했습니다", l.MiB))
				continue
			}
			if err == errCount {
				status(fmt.Sprintf("파일은 한 번에 %d개까지 보낼 수 있습니다", l.Count))
				continue
			}
			if errors.Is(err, errFiles) {
				status("공유 폴더와 파일 이름을 확인하세요")
				continue
			}
			if err != nil {
				if !errors.Is(err, errSkip) {
					status("클립보드를 읽을 수 없습니다")
				}
				continue
			}
			if len(f.outgoing) > 0 {
				// Advertise the snapshot before the files even when a copy and
				// a settings change were queued in the same event-loop turn.
				if err := writeLimits(w, l); err != nil {
					return err
				}
				status(fmt.Sprintf("파일 %d개 전송 중", len(f.outgoing)))
			}
		}
		if f.clock != 0 && a.settings().Paused {
			continue
		}
		if err := send(w, f, files); err != nil {
			return err
		}
		if f.clock != 0 {
			status("공유 중")
		}
	}
}
