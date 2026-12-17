package main

import (
	"fmt"
	"time"
)

// Only a successful remote clipboard write can enqueue a notice. Never send
// clipboard bodies, paths or names to the system notification history.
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
			if !p.Muted && !p.Paused && p.Pin != "" && a.ctx.Err() == nil {
				show(noticeText(latest))
			}
		}
	}
}
