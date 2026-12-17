package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ncruces/zenity"
)

func testFolder(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "공유 자료")
	if err := os.MkdirAll(filepath.Join(dir, "하위", "비어 있음"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"sample.txt", filepath.Join("하위", "sample.txt")} {
		if err := os.WriteFile(filepath.Join(dir, path), []byte("hello"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func sendFolderRequest(t *testing.T, a *app) {
	t.Helper()
	if !a.currentView().CanSendFolder {
		t.Fatal("folder action disabled", a.currentView().Status)
	}
	select {
	case a.sendFolder <- struct{}{}:
	case <-time.After(2 * time.Second):
		t.Fatal("request stuck")
	}
}

func TestFolderRequests(t *testing.T) {
	src, dst := testFolder(t), t.TempDir()
	offers := make(chan folderMessage, 2)
	reply := make(chan string)
	dismissed := make(chan struct{}, 1)
	picker := func(ctx context.Context, offer *folderMessage) (string, error) {
		if offer == nil {
			return src, nil
		}
		offers <- *offer
		select {
		case dir := <-reply:
			if dir == "" {
				return "", zenity.ErrCanceled
			}
			return dir, nil
		case <-ctx.Done():
			dismissed <- struct{}{}
			return "", ctx.Err()
		}
	}
	a, b, _ := linkedAppsWithPickers(t, false, false, picker, picker)
	waitView(t, a, "공유 중", true)
	waitView(t, b, "공유 중", true)
	request := func(from *app) {
		t.Helper()
		sendFolderRequest(t, from)
		select {
		case m := <-offers:
			if m.files != 2 || m.dirs != 2 || m.size != 10 || m.name != "공유 자료" {
				t.Fatal("wrong request", m)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("no offer", a.currentView().Status, b.currentView().Status)
		}
	}
	ca, cb := a.clip.(*fakeClip), b.clip.(*fakeClip)
	// A clipboard file is immediately pasteable and never opens a picker.
	path := filepath.Join(a.settings().Folder, "plain.txt")
	if err := os.WriteFile(path, []byte("ordinary"), 0600); err != nil {
		t.Fatal(err)
	}
	ca.copy(value{paths: []string{path}})
	if p := cb.next(t).paths; len(p) != 1 || filepath.Base(p[0]) != "plain.txt" {
		t.Fatal(p)
	}
	if len(offers) != 0 {
		t.Fatal("clipboard prompted for a folder")
	}
	request(a)
	cb.copy(value{text: "while choosing"})
	if ca.next(t).text != "while choosing" {
		t.Fatal("picker blocked clipboard")
	}
	reply <- ""
	waitView(t, a, "상대 PC에서 폴더를 받지 않았습니다", true)
	waitView(t, b, "폴더 수신을 취소했습니다", true)
	if entries, err := os.ReadDir(dst); err != nil || len(entries) > 0 {
		t.Fatal("unexpected stored files")
	}
	for i, pair := range [][2]*app{{a, b}, {b, a}} {
		request(pair[0])
		reply <- dst
		waitView(t, pair[1], "폴더 저장 완료", true)
		waitView(t, pair[0], "폴더 전송 완료", true)
		name := []string{"공유 자료", "공유 자료 (1)"}[i]
		for _, p := range []string{"sample.txt", filepath.Join("하위", "sample.txt")} {
			data, err := os.ReadFile(filepath.Join(dst, name, p))
			if err != nil || string(data) != "hello" {
				t.Fatal("bad contents", p, err)
			}
		}
		if fi, err := os.Stat(filepath.Join(dst, name, "하위", "비어 있음")); err != nil || !fi.IsDir() {
			t.Fatal("missing empty subfolder", err)
		}
		if i == 0 {
			if err := os.WriteFile(filepath.Join(dst, name, "sample.txt"), []byte("keep"), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	if data, err := os.ReadFile(filepath.Join(dst, "공유 자료", "sample.txt")); err != nil || string(data) != "keep" {
		t.Fatal("overwrote existing destination")
	}
	if len(ca.writes) != 0 || len(cb.writes) != 0 {
		t.Fatal("folder transfer changed clipboard")
	}
	request(a)
	togglePause(t, a)
	waitView(t, b, "상대 PC에서 공유 일시 중지됨", false)
	select {
	case <-dismissed:
	case <-time.After(time.Second):
		t.Fatal("pause left picker open")
	}
	togglePause(t, a)
	waitView(t, b, "공유 중", true)
	if !b.currentView().CanSendFolder {
		t.Fatal("did not reset folder state")
	}
}

func TestFolderValidation(t *testing.T) {
	src := testFolder(t)
	l := defaults()
	l.Count = 1
	if _, err := planFolder(t.Context(), src, l); !errors.Is(err, errCount) {
		t.Fatal("count limit", err)
	}
	if err := os.Truncate(filepath.Join(src, "sample.txt"), defaults().bytes()); err != nil {
		t.Fatal(err)
	}
	if _, err := planFolder(t.Context(), src, defaults()); !errors.Is(err, errSize) {
		t.Fatal("size limit", err)
	}
	if err := os.WriteFile(filepath.Join(src, ".env"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := planFolder(t.Context(), src, defaults()); !errors.Is(err, errFiles) {
		t.Fatal("hidden file", err)
	}
	for _, name := range []string{"../x", "/tmp/x", "a/../b", "a\\b", "C:/etc", "a//b", ".ssh/key", "appdata/a", "identity.key", "a/NUL"} {
		if folderPath(name) {
			t.Fatal("illegal path", name)
		}
	}
	dir := t.TempDir()
	m := folderMessage{name: "safe", files: 1, size: 1}
	app := testApp(t, t.Context())
	if _, err := readFolderFrame(bytes.NewReader(m.id[:]), folderData, make(chan folderTarget, 1), app); !errors.Is(err, errProtocol) {
		t.Fatal("unapproved payload")
	}
	target := folderTarget{offer: m, parent: dir, ctx: t.Context()}
	for _, path := range []string{"../bad", "missing/file", "bad\\file", "truncated"} {
		data := binary.BigEndian.AppendUint16(nil, uint16(len(path)))
		data = binary.BigEndian.AppendUint64(data, 1)
		data = append(data, path...)
		if path != "truncated" {
			data = append(data, 1)
		}
		if b, err := target.receive(bytes.NewReader(data)); err == nil {
			b.discard()
			t.Fatal("accepted bad entry", path)
		}
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
			t.Fatal("partial files remain")
		}
	}
	empty := folderTarget{offer: folderMessage{name: "empty"}, parent: dir, ctx: t.Context()}
	b, err := empty.receive(bytes.NewReader(nil))
	if err != nil {
		t.Fatal(err)
	}
	defer b.discard()
	if err := saveFolder(b, "empty"); err != nil {
		t.Fatal(err)
	}
	if list, err := os.ReadDir(filepath.Join(dir, "empty")); err != nil || len(list) != 0 {
		t.Fatal("empty root", err)
	}
}
