//go:build jellytool && !darwin && !windows && !android

package autostart

import (
	"os"
	"path/filepath"
	"testing"
)

func linuxEntries(t *testing.T) (dir string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CONFIG_DIRS", filepath.Join(home, "etc-xdg"))
	dir = filepath.Join(home, ".config", "autostart")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// Jellytool's entry has its own name; one an older Jellytool wrote under
// magpie's becomes it, and magpie's own entry is never touched.
func TestJellytoolAutostartEntryIsItsOwn(t *testing.T) {
	dir := linuxEntries(t)
	if filepath.Base(record()) != "jellytool.desktop" {
		t.Fatalf("record is %s", record())
	}
	old := filepath.Join(dir, legacyEntry)
	body := "[Desktop Entry]\nType=Application\nName=magpie\nExec=\"/opt/Jellytool/jellytool\" tray\n"
	if err := os.WriteFile(old, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Refresh(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("the legacy entry stayed")
	}
	if b, err := os.ReadFile(record()); err != nil || string(b) != body {
		t.Fatalf("not taken over: %v\n%s", err, b)
	}

	magpie := "[Desktop Entry]\nType=Application\nName=magpie\nExec=\"/usr/bin/magpie\" tray\n"
	if err := os.WriteFile(old, []byte(magpie), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Refresh(); err != nil {
		t.Fatal(err)
	}
	if err := Set(false); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(old); err != nil || string(b) != magpie {
		t.Fatalf("magpie's entry changed: %v\n%s", err, b)
	}
	if _, err := os.Stat(record()); !os.IsNotExist(err) {
		t.Fatal("Jellytool's entry stayed after Set(false)")
	}
}

// Turning Open at login on before the legacy entry was taken over leaves
// one entry, not two that would each open a copy at login.
func TestJellytoolAutostartOnRemovesItsLegacyEntry(t *testing.T) {
	dir := linuxEntries(t)
	old := filepath.Join(dir, legacyEntry)
	if err := os.WriteFile(old, []byte("[Desktop Entry]\nType=Application\nName=magpie\nExec=/opt/Jellytool/jellytool tray\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := enable("/opt/Jellytool/jellytool"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("the legacy entry stayed beside Jellytool's own")
	}
	if _, err := os.Stat(record()); err != nil {
		t.Fatal(err)
	}
}
