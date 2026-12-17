package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Only peers negotiating +folder may use these records. A request discloses
// the folder's leaf name and totals. Paths and bytes follow explicit approval.
const (
	folderOffer byte = 7 + iota
	folderAccept
	folderDecline
	folderData
	folderSaved
	folderFailed
)
const (
	maxFolderPath  = 2048
	maxFolderDepth = 32
	directorySize  = ^uint64(0)
)

type folderMessage struct {
	kind        byte
	id          [16]byte
	name        string
	files, dirs uint32
	size        uint64
}

func folderName(name string) bool {
	return safeName(name) && !strings.EqualFold(name, "AppData") && !strings.EqualFold(name, "identity.key")
}

func folderPath(path string) bool {
	if path == "" || len(path) > maxFolderPath || strings.Count(path, "/") >= maxFolderDepth {
		return false
	}
	for _, part := range strings.Split(path, "/") {
		if !folderName(part) {
			return false
		}
	}
	return true
}

func (m folderMessage) fits(l limits) bool {
	return m.files <= uint32(l.Count) && m.dirs <= maxFiles && m.size <= uint64(l.bytes()) && (m.files != 0 || m.size == 0)
}

func (m folderMessage) write(w io.Writer, kind byte) error {
	buf := append([]byte{kind}, m.id[:]...)
	if kind == folderOffer {
		buf = binary.BigEndian.AppendUint32(buf, m.files)
		buf = binary.BigEndian.AppendUint32(buf, m.dirs)
		buf = binary.BigEndian.AppendUint64(buf, m.size)
		buf = binary.BigEndian.AppendUint16(buf, uint16(len(m.name)))
		buf = append(buf, m.name...)
	}
	_, err := w.Write(buf)
	return err
}

func readFolderMessage(r io.Reader, kind byte) (folderMessage, error) {
	m := folderMessage{kind: kind}
	if _, err := io.ReadFull(r, m.id[:]); err != nil {
		return m, err
	}
	if kind != folderOffer {
		return m, nil
	}
	var h [18]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return m, err
	}
	m.files = binary.BigEndian.Uint32(h[:])
	m.dirs = binary.BigEndian.Uint32(h[4:])
	m.size = binary.BigEndian.Uint64(h[8:])
	n := binary.BigEndian.Uint16(h[16:])
	if n == 0 || n > maxName {
		return m, errProtocol
	}
	name := make([]byte, n)
	if _, err := io.ReadFull(r, name); err != nil {
		return m, err
	}
	m.name = string(name)
	if !folderName(m.name) {
		return m, errProtocol
	}
	return m, nil
}

type folderPlan struct {
	folderMessage
	dir     string
	entries []outgoingFile
}

// A manual selection grants access only to the selected tree for this
// request. It never changes the clipboard's configured source folder.
func planFolder(ctx context.Context, dir string, l limits) (*folderPlan, error) {
	dir = filepath.Clean(dir)
	if !filepath.IsAbs(dir) || !folderName(filepath.Base(dir)) {
		return nil, errFiles
	}
	fi, err := os.Lstat(dir)
	if err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return nil, errFiles
	}
	if home, e := os.UserHomeDir(); e == nil && strings.EqualFold(filepath.Clean(home), dir) {
		return nil, errFiles
	}
	s, err := allowFiles(dir)
	if err != nil {
		return nil, err
	}
	defer s.close()
	plan := &folderPlan{dir: dir}
	plan.name = filepath.Base(dir)
	rand.Read(plan.id[:])
	seen := map[string]bool{}
	err = fs.WalkDir(s.root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if path == "." {
			return nil
		}
		key := strings.ToLower(path)
		if !folderPath(path) || seen[key] {
			return errFiles
		}
		seen[key] = true
		rel := filepath.FromSlash(path)
		info, err := s.root.Lstat(rel)
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return errFiles
		}
		switch {
		case info.IsDir() && d.IsDir():
			plan.dirs++
			if plan.dirs > maxFiles {
				return errCount
			}
		case info.Mode().IsRegular() && !d.IsDir():
			plan.files++
			if plan.files > uint32(l.Count) {
				return errCount
			}
			if info.Size() < 0 || uint64(info.Size()) > uint64(l.bytes())-plan.size {
				return errSize
			}
			plan.size += uint64(info.Size())
		default:
			return errFiles
		}
		plan.entries = append(plan.entries, outgoingFile{path, rel, info})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return plan, nil
}

func (p *folderPlan) send(w io.Writer) error {
	s, err := allowFiles(p.dir)
	if err != nil {
		return err
	}
	defer s.close()
	b := bufio.NewWriterSize(w, 64<<10)
	if err := p.write(b, folderData); err != nil {
		return err
	}
	for _, item := range p.entries {
		size := directorySize
		if !item.info.IsDir() {
			size = uint64(item.info.Size())
		}
		var h [10]byte
		binary.BigEndian.PutUint16(h[:], uint16(len(item.name)))
		binary.BigEndian.PutUint64(h[2:], size)
		if _, err := b.Write(h[:]); err != nil {
			return err
		}
		if _, err := b.WriteString(item.name); err != nil {
			return err
		}
		if size != directorySize {
			if err := s.writeFile(b, item); err != nil {
				return err
			}
		}
	}
	return b.Flush()
}

type folderTarget struct {
	offer  folderMessage
	parent string
	ctx    context.Context
}

// Use a fresh private staging directory on the chosen filesystem. Nothing
// joins the user's existing tree until every entry and total has matched.
func (t folderTarget) receive(r io.Reader) (*batch, error) {
	if err := t.ctx.Err(); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(t.parent, ".noclip-receiving-")
	if err != nil {
		return nil, err
	}
	b := &batch{dir: dir}
	ok := false
	defer func() {
		if !ok {
			b.discard()
		}
	}()
	remaining := t.offer
	seen := map[string]bool{}
	dirs := map[string]bool{"": true}
	for remaining.files > 0 || remaining.dirs > 0 {
		if err := t.ctx.Err(); err != nil {
			return nil, err
		}
		var h [10]byte
		if _, err := io.ReadFull(r, h[:]); err != nil {
			return nil, err
		}
		length, size := binary.BigEndian.Uint16(h[:]), binary.BigEndian.Uint64(h[2:])
		if length == 0 || length > maxFolderPath {
			return nil, errProtocol
		}
		name := make([]byte, length)
		if _, err := io.ReadFull(r, name); err != nil {
			return nil, err
		}
		path := string(name)
		parent := ""
		if i := strings.LastIndexByte(path, '/'); i >= 0 {
			parent = path[:i]
		}
		key := strings.ToLower(path)
		if !folderPath(path) || seen[key] || !dirs[parent] {
			return nil, errProtocol
		}
		seen[key] = true
		rel := filepath.FromSlash(path)
		if size == directorySize {
			if remaining.dirs == 0 {
				return nil, errProtocol
			}
			if err := os.Mkdir(filepath.Join(dir, rel), 0700); err != nil {
				return nil, err
			}
			dirs[path] = true
			remaining.dirs--
		} else {
			if remaining.files == 0 || size > remaining.size {
				return nil, errProtocol
			}
			if err := b.receiveFile(r, rel, int64(size)); err != nil {
				return nil, err
			}
			remaining.files--
			remaining.size -= size
		}
	}
	if remaining.size != 0 {
		return nil, errProtocol
	}
	if err := t.ctx.Err(); err != nil {
		return nil, err
	}
	ok = true
	return b, nil
}

func saveFolder(b *batch, name string) error {
	if b == nil || b.dir == "" || !folderName(name) {
		return errProtocol
	}
	parent := filepath.Dir(b.dir)
	for n := 0; n < 10000; n++ {
		leaf := name
		if n > 0 {
			leaf = fmt.Sprintf("%s (%d)", name, n)
		}
		path := filepath.Join(parent, leaf)
		if _, err := os.Lstat(path); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := renameFolder(b.dir, path); err != nil {
			if errors.Is(err, os.ErrExist) {
				continue
			}
			return err
		}
		b.dir = ""
		return nil
	}
	return os.ErrExist
}
