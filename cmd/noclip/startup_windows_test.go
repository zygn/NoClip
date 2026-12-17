package main

import (
	"crypto/rand"
	"errors"
	"strings"
	"testing"

	"golang.org/x/sys/windows/registry"
)

// Never test against the real logon key.
func TestLoginEntry(t *testing.T) {
	key := "Software\\NoClip-Test-" + rand.Text()
	entry := loginEntry{key, "C:\\한글 경로\\NoClip.exe"}
	expect := func(e loginEntry, want bool) {
		t.Helper()
		if got, err := e.enabled(); err != nil || got != want {
			t.Fatalf("enabled = %t, %v, want %t", got, err, want)
		}
	}
	expect(entry, false)
	if err := entry.set(false); err != nil {
		t.Fatal(err)
	}
	k, existed, err := registry.CreateKey(registry.CURRENT_USER, key, registry.ALL_ACCESS)
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	if existed {
		t.Fatal("unexpected existing test key")
	}
	t.Cleanup(func() {
		if err := registry.DeleteKey(registry.CURRENT_USER, key); err != nil {
			t.Error(err)
		}
	})
	if err := k.SetStringValue("Unrelated", "untouched"); err != nil {
		t.Fatal(err)
	}
	if err := entry.set(true); err != nil {
		t.Fatal(err)
	}
	expect(loginEntry{key, strings.ToUpper(entry.exe)}, true)
	if s, kind, err := k.GetStringValue(loginName); err != nil || kind != registry.SZ || s != "\""+entry.exe+"\"" {
		t.Fatalf("unexpected value %q, %d, %v", s, kind, err)
	}
	moved := loginEntry{key, "D:\\새 버전\\NoClip.exe"}
	expect(moved, false)
	if err := moved.set(true); err != nil {
		t.Fatal(err)
	}
	if err := entry.set(false); err != nil {
		t.Fatal(err)
	}
	expect(moved, true)
	if err := moved.set(false); err != nil {
		t.Fatal(err)
	}
	expect(moved, false)
	if _, _, err := k.GetStringValue(loginName); !errors.Is(err, registry.ErrNotExist) {
		t.Fatal("value left behind")
	}
	for _, raw := range []string{"\"C:\\other.exe\"", "\"" + entry.exe + "\" --custom"} {
		if err := k.SetStringValue(loginName, raw); err != nil {
			t.Fatal(err)
		}
		if entry.set(true) == nil || entry.set(false) == nil {
			t.Fatal("expected name conflict")
		}
		if s, _, err := k.GetStringValue(loginName); err != nil || s != raw {
			t.Fatal("other command changed")
		}
	}
	if s, _, err := k.GetStringValue("Unrelated"); err != nil || s != "untouched" {
		t.Fatal("unrelated value changed")
	}
}

func TestLoginRejectsInvalidPath(t *testing.T) {
	for _, exe := range []string{"", "relative.exe", "C:\\bad\"name.exe", "C:\\" + strings.Repeat("a", 260) + ".exe"} {
		if err := (loginEntry{"Software\\NoClip-Invalid-" + rand.Text(), exe}).set(true); err == nil {
			t.Fatalf("unexpected success for %q", exe)
		}
	}
}
