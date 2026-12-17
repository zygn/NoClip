package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"os/exec"
	"strconv"
	"strings"

	"github.com/ncruces/zenity"
)

// The GTK form runs in its own process, never on GNOME Shell's UI thread.
//
//go:embed limit_dialog.js
var gtkForm string

func editLimits(ctx context.Context, prev limits) (limits, bool) {
	args, _ := json.Marshal(struct {
		Current, Defaults limits
		Counts, Sizes     []int
	}{prev, defaults(), countSteps, sizeSteps})
	result, err := exec.CommandContext(ctx, "gjs", "-c", gtkForm, string(args)).Output()
	if ctx.Err() != nil {
		return prev, false
	}
	if err != nil {
		return fallbackLimits(ctx, prev)
	}
	fields := strings.Fields(string(result))
	if len(fields) != 2 {
		return prev, false
	}
	v := parseLimits(fields[0], fields[1])
	return v, v.valid()
}

// Retain one-window editing on minimal desktops without GJS or GTK 3.
func fallbackLimits(ctx context.Context, prev limits) (limits, bool) {
	c, m := strconv.Itoa(prev.Count), strconv.Itoa(prev.MiB)
	for ctx.Err() == nil {
		out, err := exec.CommandContext(ctx, "zenity", "--forms", "--title=NoClip 파일 수신 한도", "--text=비워 둔 항목은 현재 값을 유지합니다.\n슬라이더를 사용하려면 GJS와 GTK 3이 필요합니다.", "--separator=|", "--add-entry=파일 수 (현재 "+c+"개)", "--add-entry=총용량 (현재 "+m+" MiB)", "--ok-label=저장", "--cancel-label=취소").Output()
		if err != nil {
			return prev, false
		}
		fields := strings.Split(strings.TrimSpace(string(out)), "|")
		if len(fields) != 2 {
			return prev, false
		}
		if fields[0] == "" {
			fields[0] = c
		}
		if fields[1] == "" {
			fields[1] = m
		}
		v := parseLimits(fields[0], fields[1])
		if v.valid() {
			return v, true
		}
		zenity.Error("파일 수는 1~1,024개, 총용량은 1~1,048,576 MiB 범위로 입력하세요.", zenity.Title("파일 수신 한도"), zenity.Context(ctx))
	}
	return prev, false
}
