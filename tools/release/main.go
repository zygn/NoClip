// Command release builds both NoClip distributions from the repository root.
// It uses only the Go toolchain and does not publish or sign any artifacts.
package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

const version = "1.0"

type entry struct {
	src, name string
	mode      int64
}

func file(path string) entry { return entry{path, path, 0644} }

func main() {
	if err := release(); err != nil {
		log.Fatal(err)
	}
}

func run(target, arch string, args ...string) error {
	cmd := exec.Command("go", args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if target != "" {
		cmd.Env = append(cmd.Env, "GOOS="+target, "GOARCH="+arch)
		if arch == "arm" {
			cmd.Env = append(cmd.Env, "GOARM=7")
		}
	}
	return cmd.Run()
}

func release() error {
	if err := run("", "", "generate", "./cmd/noclip"); err != nil {
		return err
	}
	if err := os.MkdirAll("dist", 0755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("dist", ".build-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	common := []entry{file("LICENSE"), file("THIRD_PARTY_NOTICES.md"), file("assets/NOTICE.md"), {"docs/USAGE.md", "README.md", 0644}}
	paths, err := filepath.Glob("licenses/*.txt")
	if err != nil {
		return err
	}
	if len(paths) == 0 {
		return fmt.Errorf("no third-party licenses found")
	}
	for _, p := range paths {
		common = append(common, file(filepath.ToSlash(p)))
	}
	win := append([]entry(nil), common...)
	linux := append([]entry(nil), common...)
	linux = append(linux, entry{"packaging/linux/install-gnome.sh", "install-gnome.sh", 0755}, entry{"assets/NoClip.svg", "gnome/noclip.svg", 0644})
	for _, p := range []string{"gnome/COPYING", "gnome/README.md", "gnome/metadata.json", "gnome/extension.js", "gnome/legacy/metadata.json", "gnome/legacy/extension.js"} {
		linux = append(linux, file(p))
	}
	for _, target := range []struct{ os, arch, name string }{
		{"windows", "amd64", "NoClip.exe"},
		{"linux", "amd64", "bin/noclip-amd64"},
		{"linux", "arm64", "bin/noclip-arm64"},
		{"linux", "arm", "bin/noclip-armv7"},
	} {
		bin := filepath.Join(tmp, filepath.Base(target.name))
		ld := "-s -w"
		if target.os == "windows" {
			ld += " -H=windowsgui"
		}
		fmt.Println("Building", target.os, target.arch)
		if err := run(target.os, target.arch, "build", "-mod=readonly", "-trimpath", "-buildvcs=false", "-ldflags", ld, "-o", bin, "./cmd/noclip"); err != nil {
			return err
		}
		item := entry{bin, target.name, 0755}
		if target.os == "windows" {
			win = append(win, item)
		} else {
			linux = append(linux, item)
		}
	}
	prefix := "NoClip-v" + version
	var sums strings.Builder
	for _, pkg := range []struct {
		name, ext string
		files     []entry
	}{
		{prefix + "-Windows-x64", ".zip", win},
		{prefix + "-Linux", ".tar.gz", linux},
	} {
		name := pkg.name + pkg.ext
		f, err := os.Create(filepath.Join(tmp, name))
		if err != nil {
			return err
		}
		digest := sha256.New()
		err = archive(io.MultiWriter(f, digest), pkg.name+"/", pkg.ext, pkg.files)
		closeErr := f.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		if err := os.Rename(filepath.Join(tmp, name), filepath.Join("dist", name)); err != nil {
			return err
		}
		fmt.Fprintf(&sums, "%x  %s\n", digest.Sum(nil), name)
	}
	fmt.Print(sums.String())
	return os.WriteFile("dist/SHA256SUMS", []byte(sums.String()), 0644)
}

func archive(out io.Writer, prefix, ext string, files []entry) error {
	sort.Slice(files, func(i, j int) bool { return files[i].name < files[j].name })
	if ext == ".zip" {
		w := zip.NewWriter(out)
		for _, item := range files {
			b, err := os.ReadFile(item.src)
			if err != nil {
				return err
			}
			header := &zip.FileHeader{Name: prefix + item.name, Method: zip.Deflate, ModifiedDate: 33}
			header.SetMode(os.FileMode(item.mode))
			dst, err := w.CreateHeader(header)
			if err != nil {
				return err
			}
			if _, err = dst.Write(b); err != nil {
				return err
			}
		}
		return w.Close()
	}
	gz := gzip.NewWriter(out)
	w := tar.NewWriter(gz)
	for _, item := range files {
		b, err := os.ReadFile(item.src)
		if err != nil {
			return err
		}
		h := &tar.Header{Name: prefix + item.name, Mode: item.mode, Size: int64(len(b)), Typeflag: tar.TypeReg}
		if err = w.WriteHeader(h); err != nil {
			return err
		}
		if _, err = w.Write(b); err != nil {
			return err
		}
	}
	if err := w.Close(); err != nil {
		return err
	}
	return gz.Close()
}
