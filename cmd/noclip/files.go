package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxName = 220
)

// The clipboard contains local paths. The network only carries base names
// and file bytes. A text string is never interpreted as a local path.
type value struct {
	text  string
	paths []string
}

func (v value) digest() [32]byte {
	if len(v.paths) > 0 {
		return sha256.Sum256([]byte("files\x00" + strings.Join(v.paths, "\x00")))
	}
	return sha256.Sum256([]byte("text\x00" + v.text))
}

type outgoingFile struct {
	name, rel string
	info      os.FileInfo
}
type batch struct {
	dir   string
	paths []string
}

func (b *batch) discard() {
	if b != nil && b.dir != "" {
		os.RemoveAll(b.dir)
		b.dir = ""
	}
}
func (s *storage) keep(b *batch) {
	s.batches = append(s.batches, b.dir)
	b.dir = ""
	if len(s.batches) > 8 {
		os.RemoveAll(s.batches[0])
		s.batches = s.batches[1:]
	}
}

type storage struct {
	dir     string
	root    *os.Root
	batches []string
}

func allowFiles(dir string) (*storage, error) {
	if dir == "" {
		return nil, nil
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if filepath.Dir(abs) == abs || strings.HasPrefix(abs, "\\\\") {
		return nil, errors.New("choose a local subdirectory for -files")
	}
	root, err := os.OpenRoot(abs)
	if err != nil {
		return nil, err
	}
	return &storage{dir: abs, root: root}, nil
}
func (s *storage) close() {
	if s == nil {
		return
	}
	s.root.Close()
	s.clearBatches()
}
func (s *storage) clearBatches() {
	for _, d := range s.batches {
		os.RemoveAll(d)
	}
	s.batches = nil
}

// Enforce the same leaf-name constraints on both platforms, including NTFS
// streams, device aliases, hidden Unix files and misleading bidi overrides.
func safeName(name string) bool {
	if name == "" || len(name) > maxName || !utf8.ValidString(name) || name[0] == '.' || strings.HasSuffix(name, ".") || strings.TrimSpace(name) != name || strings.ContainsAny(name, "/\\:*?\"<>|") {
		return false
	}
	for _, r := range name {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return false
		}
	}
	part, _, _ := strings.Cut(name, ".")
	part = strings.ToUpper(strings.TrimSpace(part))
	switch part {
	case "AUX", "CON", "PRN", "NUL", "CONIN$", "CONOUT$", "CLOCK$":
		return false
	}
	if strings.HasPrefix(part, "COM") || strings.HasPrefix(part, "LPT") {
		if len([]rune(part)) == 4 && strings.ContainsAny(part[3:], "0123456789¹²³") {
			return false
		}
	}
	return true
}

func (s *storage) collect(paths []string, l limits) ([]outgoingFile, error) {
	if len(paths) > l.Count {
		return nil, errCount
	}
	if s == nil || len(paths) == 0 {
		return nil, errSkip
	}
	var out []outgoingFile
	left := l.bytes()
	seen := map[string]bool{}
	for _, p := range paths {
		if !filepath.IsAbs(p) || strings.HasPrefix(p, "\\\\") {
			return nil, errSkip
		}
		rel, err := filepath.Rel(s.dir, p)
		if err != nil || !filepath.IsLocal(rel) || rel == "." {
			return nil, errSkip
		}
		// Do not follow links or open special files. Root additionally
		// confines the open to the configured subtree if paths race.
		prefix := ""
		for _, part := range strings.Split(rel, string(os.PathSeparator)) {
			if !safeName(part) || strings.EqualFold(part, "AppData") || strings.EqualFold(part, "identity.key") {
				return nil, errSkip
			}
			prefix = filepath.Join(prefix, part)
			fi, err := s.root.Lstat(prefix)
			if err != nil || fi.Mode()&os.ModeSymlink != 0 || (!fi.IsDir() && !fi.Mode().IsRegular()) {
				return nil, errSkip
			}
		}
		name := filepath.Base(rel)
		key := strings.ToLower(name)
		if seen[key] {
			return nil, errSkip
		}
		seen[key] = true
		info, err := s.root.Lstat(rel)
		if err != nil || !info.Mode().IsRegular() {
			return nil, errSkip
		}
		if info.Size() > left {
			return nil, errSize
		}
		left -= info.Size()
		out = append(out, outgoingFile{name, rel, info})
	}
	return out, nil
}

// Reopen each vetted file under the restricted root and check its identity.
// A large transfer never requires the full payload to fit in memory.
func (s *storage) writeFile(w io.Writer, item outgoingFile) error {
	f, err := s.root.Open(item.rel)
	if err != nil {
		return err
	}
	defer f.Close()
	current, err := f.Stat()
	if err != nil || !os.SameFile(item.info, current) || !current.Mode().IsRegular() || item.info.Size() != current.Size() || !item.info.ModTime().Equal(current.ModTime()) {
		return errFiles
	}
	_, err = io.CopyN(w, f, current.Size())
	return err
}
func (b *batch) receiveFile(r io.Reader, name string, size int64) error {
	path := filepath.Join(b.dir, name)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, writeErr := io.CopyN(f, r, size)
	if err = errors.Join(writeErr, f.Close()); err != nil {
		return err
	}
	if err = markDownload(path); err != nil {
		return fmt.Errorf("cannot mark downloaded file: %w", err)
	}
	b.paths = append(b.paths, path)
	return nil
}
