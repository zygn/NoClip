package main

import (
	"github.com/zygn/NoClip/assets"

	"fyne.io/systray"
)

func (a *app) tray() error {
	done := make(chan struct{})
	systray.Run(func() {
		systray.SetIcon(assets.TrayIconFor(false))
		systray.SetTooltip("NoClip")
		label := func(text string) *systray.MenuItem { m := systray.AddMenuItem(text, ""); m.Disable(); return m }
		label("NoClip 1.0")
		status := label("시작 중")
		local := label("내 IP")
		remote := label("상대 IP")
		code := label("확인 코드")
		systray.AddSeparator()
		ip := systray.AddMenuItem("IP로 연결하기", "")
		sendFolder := systray.AddMenuItem("폴더 보내기", "상대 PC가 저장 위치를 선택하면 폴더를 보냅니다")
		sendFolder.Disable()
		folder := systray.AddMenuItem("클립보드 공유 범위 설정", "")
		limits := systray.AddMenuItem("파일 수신 한도", "")
		mute := systray.AddMenuItem("수신 알림 끄기", "")
		a.addStartupMenu()
		systray.AddSeparator()
		pause := systray.AddMenuItem("공유 일시 중지", "")
		forget := systray.AddMenuItem("기기 등록 해제", "")
		systray.AddSeparator()
		quit := systray.AddMenuItem(quitTitle, "")
		go func() { defer close(done); a.control() }()
		go func() {
			sharing := false
			for {
				var action string
				select {
				case <-a.ctx.Done():
					systray.Quit()
					return
				case v := <-a.views:
					if sharing != v.Sharing {
						sharing = v.Sharing
						systray.SetIcon(assets.TrayIconFor(sharing))
					}
					status.SetTitle(v.Status)
					if v.CanSendFolder {
						sendFolder.Enable()
					} else {
						sendFolder.Disable()
					}
					systray.SetTooltip("NoClip\n" + v.Status)
					local.SetTitle("내 IP   " + v.Local)
					if v.IP == "" {
						remote.SetTitle("등록된 기기 없음")
						forget.Disable()
					} else {
						remote.SetTitle("상대 IP   " + v.IP)
						forget.Enable()
					}
					if v.Code == "" {
						code.Hide()
					} else {
						code.SetTitle("확인 코드   " + v.Code)
						code.Show()
					}
					limits.SetTitle("수신 한도  (" + v.LimitTitle + ")")
					if v.Muted {
						mute.SetTitle("수신 알림 켜기")
					} else {
						mute.SetTitle("수신 알림 끄기")
					}
					pause.SetTitle(v.PauseTitle)
					continue
				case <-ip.ClickedCh:
					action = "ip"
				case <-folder.ClickedCh:
					action = "folder"
				case <-sendFolder.ClickedCh:
					action = "sendFolder"
				case <-limits.ClickedCh:
					action = "limits"
				case <-mute.ClickedCh:
					action = "mute"
				case <-pause.ClickedCh:
					action = "pause"
				case <-forget.ClickedCh:
					action = "forget"
				case <-quit.ClickedCh:
					action = "quit"
				}
				select {
				case a.events <- action:
				case <-a.ctx.Done():
					systray.Quit()
					return
				}
			}
		}()
	}, a.cancel)
	a.cancel()
	<-done
	return nil
}
