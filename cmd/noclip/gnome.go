package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"strings"
	"sync"
)

const gnomeFiles = "x-special/gnome-copied-files"
const uris = "text/uri-list"

func fileSelection(mime, raw string) (value, error) {
	raw = strings.TrimRight(strings.ReplaceAll(raw, "\r\n", "\n"), "\n\x00")
	lines := strings.Split(raw, "\n")
	if mime == gnomeFiles {
		if lines[0] != "copy" {
			return value{}, errSkip
		}
		lines = lines[1:]
	}
	var v value
	for _, line := range lines {
		if mime == uris && strings.HasPrefix(line, "#") {
			continue
		}
		u, err := url.Parse(line)
		if err != nil || u.Scheme != "file" || u.User != nil || (u.Host != "" && u.Host != "localhost") || u.RawQuery != "" || u.Fragment != "" || !strings.HasPrefix(u.Path, "/") || strings.ContainsRune(u.Path, 0) {
			return value{}, errSkip
		}
		v.paths = append(v.paths, u.Path)
		if len(v.paths) > maxFiles {
			return value{}, errFiles
		}
	}
	if len(v.paths) == 0 {
		return value{}, errSkip
	}
	return v, nil
}
func mimeData(v value, gnome bool) (string, string) {
	if len(v.paths) == 0 {
		return "text/plain;charset=utf-8", v.text
	}
	var list []string
	for _, p := range v.paths {
		list = append(list, (&url.URL{Scheme: "file", Path: p}).String())
	}
	if gnome {
		return gnomeFiles, "copy\n" + strings.Join(list, "\n")
	}
	return uris, strings.Join(list, "\r\n") + "\r\n"
}

// A GNOME Shell extension starts the daemon and owns both ends of its private
// pipes. Clipboard updates never pass through a public D-Bus interface.
type bridge struct {
	mu      sync.Mutex
	writeMu sync.Mutex
	latest  value
	out     chan<- struct{}
	epoch   uint64
}
type message struct {
	Op         string
	View       *display
	Mime, Data string
	Epoch      uint64
}

func (b *bridge) emit(m message) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	return json.NewEncoder(os.Stdout).Encode(m)
}
func (b *bridge) Read() (value, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	v := b.latest
	b.latest = value{}
	return v, nil
}
func (b *bridge) Write(v value) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.latest = value{}
	mime, data := mimeData(v, true)
	return b.emit(message{Op: "put", Mime: mime, Data: data})
}
func (b *bridge) Watch(ctx context.Context, out chan<- struct{}) error {
	b.mu.Lock()
	b.epoch++
	b.out = out
	b.latest = value{}
	err := b.emit(message{Op: "start", Epoch: b.epoch})
	b.mu.Unlock()
	if err != nil {
		return err
	}
	<-ctx.Done()
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.out == out {
		b.out = nil
		b.latest = value{}
		b.emit(message{Op: "stop"})
	}
	return ctx.Err()
}
func (b *bridge) copied(m message) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.out == nil || m.Epoch != b.epoch {
		return
	}
	var v value
	var err error
	switch m.Mime {
	case gnomeFiles, uris:
		v, err = fileSelection(m.Mime, m.Data)
	case "text":
		v.text = m.Data
	default:
		return
	}
	if err == nil {
		b.latest = v
		notify(b.out)
	}
}
func (a *app) gnome() error {
	if os.Getenv("NOCLIP_SHELL") != "1" {
		return errors.New("GNOME 확장에서 시작하세요")
	}
	b := &bridge{}
	a.clip = b
	go a.noticeLoop(desktopNotice)
	go func() {
		defer a.cancel()
		scanner := bufio.NewScanner(os.Stdin)
		scanner.Buffer(nil, 4*1024*1024)
		for scanner.Scan() {
			var m message
			if json.Unmarshal(scanner.Bytes(), &m) != nil {
				return
			}
			if m.Op == "copy" {
				b.copied(m)
				continue
			}
			select {
			case a.events <- m.Op:
			case <-a.ctx.Done():
				return
			}
		}
	}()
	go func() {
		for {
			select {
			case v := <-a.views:
				if b.emit(message{Op: "status", View: &v}) != nil {
					a.cancel()
					return
				}
			case <-a.ctx.Done():
				return
			}
		}
	}()
	a.control()
	return nil
}
