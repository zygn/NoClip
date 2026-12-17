package main

import (
	"fmt"
	"time"
)

// Non-negative values represent a successful copy (zero for text).
const (
	peerPauseNotice      = -1
	folderReceivedNotice = -2
	folderSentNotice     = -3
	folderDeclinedNotice = -4
	folderBlockedNotice  = -5
)

// Keep clipboard bodies, paths and names out of notification history.
func (a *app) received(count int) {
	if a.notices == nil || a.settings().Muted {
		return
	}
	select {
	case a.notices <- count:
		return
	default:
	}
	select {
	case <-a.notices:
	default:
	}
	select {
	case a.notices <- count:
	default:
	}
}
func noticeText(count int) string {
	switch count {
	case folderDeclinedNotice:
		return "상대 PC에서 폴더를 받지 않았습니다."
	case folderBlockedNotice:
		return "폴더를 보낼 수 없습니다. NoClip 메뉴에서 이유를 확인하세요."
	case folderReceivedNotice:
		return "받은 폴더를 선택한 위치에 저장했습니다."
	case folderSentNotice:
		return "상대 PC에 폴더를 저장했습니다."
	case peerPauseNotice:
		return "상대 PC에서 공유를 일시 중지했습니다."
	}
	if count > 0 {
		return fmt.Sprintf("파일 %d개를 받았습니다. 원하는 폴더에 붙여넣으세요.", count)
	}
	return "상대 PC에서 복사한 텍스트를 붙여넣을 수 있습니다."
}
func (a *app) noticeLoop(show func(string)) {
	var pending <-chan time.Time
	var latest int
	for {
		select {
		case <-a.ctx.Done():
			return
		case latest = <-a.notices:
			pending = time.After(250 * time.Millisecond)
		case <-pending:
			pending = nil
			p := a.settings()
			v := a.currentView()
			relevant := v.Sharing && latest != peerPauseNotice || v.PeerPaused && latest == peerPauseNotice
			if relevant && !p.Muted && !p.Paused && p.Pin != "" && a.ctx.Err() == nil {
				show(noticeText(latest))
			}
		}
	}
}
