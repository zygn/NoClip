package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"

	"github.com/ncruces/zenity"
)

// A nil offer selects an outgoing directory. For incoming offers, choosing
// the parent directory is the approval. Neither local path goes on the wire.
type folderPicker func(context.Context, *folderMessage) (string, error)

func chooseFolder(ctx context.Context, offer *folderMessage) (string, error) {
	title, button := "NoClip 보낼 폴더 선택", "보내기"
	if offer != nil {
		size := fmt.Sprintf("%d B", offer.size)
		if offer.size >= 1<<20 {
			size = fmt.Sprintf("%.2f MiB", float64(offer.size)/(1<<20))
		} else if offer.size >= 1024 {
			size = fmt.Sprintf("%.1f KiB", float64(offer.size)/1024)
		}
		title = fmt.Sprintf("NoClip 저장 위치 선택  %s  (파일 %d개, %s)", offer.name, offer.files, size)
		button = "여기에 저장"
	}
	defer guardFolderDialog(ctx, title)()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return zenity.SelectFile(zenity.Title(title), zenity.Directory(), zenity.OKLabel(button), zenity.CancelLabel("취소"), zenity.Context(ctx))
}

func supportsFolders(c net.Conn) bool {
	conn, ok := c.(*tls.Conn)
	if !ok {
		return false
	}
	p := conn.ConnectionState().NegotiatedProtocol
	return p == protocol+folderSupport || p == pairingProtocol+folderSupport
}

type folderChoice struct {
	path string
	plan *folderPlan
	err  error
}

// Only the session loop changes this state or writes to the TLS stream.
// A separate picker keeps clipboard traffic, pause and keepalives responsive.
type folderSession struct {
	enabled  bool
	ctx      context.Context
	cancel   context.CancelFunc
	choice   <-chan folderChoice
	outgoing *folderPlan
	incoming *folderMessage
	approved chan folderTarget
	sent     bool
	progress string
}

func (s *folderSession) reset() {
	if s.cancel != nil {
		s.cancel()
	}
	select {
	case <-s.approved:
	default:
	}
	*s = folderSession{enabled: s.enabled, approved: s.approved}
}

func (s *folderSession) pick(parent context.Context, a *app, offer *folderMessage) {
	s.ctx, s.cancel = context.WithCancel(parent)
	s.incoming = offer
	s.progress = "보낼 폴더 선택 중"
	if offer != nil {
		s.progress = "저장 위치 선택 중"
	}
	ch := make(chan folderChoice, 1)
	s.choice = ch
	go func(ctx context.Context) {
		dir, err := a.pickFolder(ctx, offer)
		if err == nil && (!filepath.IsAbs(dir) || strings.HasPrefix(dir, "\\\\")) {
			err = errFiles
		}
		choice := folderChoice{path: dir, err: err}
		if err == nil && offer == nil {
			choice.plan, choice.err = planFolder(ctx, dir, a.settings().Limits)
		}
		if err == nil && offer != nil {
			if fi, e := os.Stat(dir); e != nil || !fi.IsDir() {
				choice.err = errFiles
			}
		}
		ch <- choice
	}(s.ctx)
}

func (s *folderSession) finish(message string) (string, error) {
	s.reset()
	return message, nil
}

func (s *folderSession) selected(w io.Writer, c folderChoice, a *app) (string, error) {
	l := a.settings().Limits
	s.choice = nil
	if s.incoming != nil {
		m := *s.incoming
		if c.err != nil || !m.fits(l) {
			if err := m.write(w, folderDecline); err != nil {
				return "", err
			}
			if c.err != nil && !errors.Is(c.err, zenity.ErrCanceled) {
				return s.finish("저장 위치를 확인하세요")
			}
			return s.finish("폴더 수신을 취소했습니다")
		}
		s.progress = "폴더 받는 중"
		s.approved <- folderTarget{offer: m, parent: c.path, ctx: s.ctx}
		return s.progress, m.write(w, folderAccept)
	}
	if errors.Is(c.err, zenity.ErrCanceled) {
		return s.finish("공유 중")
	}
	if c.err != nil || !c.plan.fits(l) {
		a.received(folderBlockedNotice)
	}
	switch {
	case errors.Is(c.err, errCount):
		return s.finish("폴더 안의 파일 또는 폴더 수가 한도를 초과했습니다")
	case errors.Is(c.err, errSize):
		return s.finish("폴더 용량이 수신 한도를 초과했습니다")
	case c.err != nil:
		return s.finish("폴더를 보낼 수 없습니다. 숨김 파일, 링크와 파일 이름을 확인하세요")
	case !c.plan.fits(l):
		return s.finish("수신 한도가 변경되었습니다. 다시 시도하세요")
	}
	s.outgoing = c.plan
	s.progress = "상대 PC의 저장 위치 선택 대기 중"
	return s.progress, c.plan.write(w, folderOffer)
}

func (s *folderSession) handle(ctx context.Context, a *app, w io.Writer, f frame, active bool, status func(string)) (string, error) {
	m := f.folder
	defer f.incoming.discard()
	if m.kind == folderOffer {
		if !active || s.cancel != nil || !m.fits(a.settings().Limits) || a.pickFolder == nil {
			return "", m.write(w, folderDecline)
		}
		s.pick(ctx, a, m)
		return s.progress, nil
	}
	if !active || s.cancel == nil {
		return "", nil
	} // stale response after pause
	if m.kind == folderData {
		if s.incoming == nil || s.incoming.id != m.id || s.choice != nil {
			return "", errProtocol
		}
		if err := saveFolder(f.incoming, s.incoming.name); err != nil {
			if err = m.write(w, folderFailed); err != nil {
				return "", err
			}
			return s.finish("폴더를 저장하지 못했습니다. 저장 위치를 확인하세요")
		}
		a.received(folderReceivedNotice)
		if err := m.write(w, folderSaved); err != nil {
			return "", err
		}
		return s.finish("폴더 저장 완료")
	}
	if m.kind == folderFailed && s.incoming != nil && s.incoming.id == m.id {
		return s.finish("상대 PC에서 폴더 전송을 취소했습니다")
	}
	if s.outgoing == nil || s.outgoing.id != m.id {
		return "", nil
	}
	switch m.kind {
	case folderAccept:
		if s.sent {
			return "", errProtocol
		}
		if !s.outgoing.fits(a.settings().Limits) {
			if err := m.write(w, folderFailed); err != nil {
				return "", err
			}
			return s.finish("수신 한도가 변경되었습니다. 다시 시도하세요")
		}
		s.progress = "폴더 보내는 중"
		status(s.progress)
		if err := s.outgoing.send(w); err != nil {
			return "", err
		}
		s.sent = true
		s.progress = "상대 PC의 저장 완료 대기 중"
		return s.progress, nil
	case folderDecline:
		a.received(folderDeclinedNotice)
		return s.finish("상대 PC에서 폴더를 받지 않았습니다")
	case folderSaved:
		if !s.sent {
			return "", errProtocol
		}
		a.received(folderSentNotice)
		return s.finish("폴더 전송 완료")
	case folderFailed:
		return s.finish("상대 PC에서 폴더를 저장하지 못했습니다")
	}
	return "", errProtocol
}

func readFolderFrame(r io.Reader, kind byte, approved <-chan folderTarget, a *app) (frame, error) {
	m, err := readFolderMessage(r, kind)
	if err != nil {
		return frame{}, err
	}
	f := frame{folder: &m}
	if kind == folderData {
		select {
		case target := <-approved:
			p := a.settings()
			if target.offer.id != m.id || p.Paused || !target.offer.fits(p.Limits) {
				return frame{}, errProtocol
			}
			f.incoming, err = target.receive(r)
		default:
			return frame{}, errProtocol
		}
	}
	return f, err
}
