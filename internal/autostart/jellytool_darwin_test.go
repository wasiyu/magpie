//go:build jellytool && darwin

package autostart

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func legacyAgent(t *testing.T, home, exe string) string {
	t.Helper()
	p := filepath.Join(home, "Library", "LaunchAgents", legacyLabel+".plist")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	b := strings.Replace(olderPlist, "/Applications/Tom &amp; Jerry/magpie.app/Contents/MacOS/magpie", exe, 1)
	if err := os.WriteFile(p, []byte(b), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// Jellytool's Open at login is its own launch agent, never magpie's.
func TestJellytoolLaunchAgentIsItsOwn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := Set(true); err != nil {
		t.Fatal(err)
	}
	if filepath.Base(record()) != "com.jellytoken.jellytool.plist" {
		t.Fatalf("record is %s", record())
	}
	b, _ := os.ReadFile(record())
	if !strings.Contains(string(b), "<string>com.jellytoken.jellytool</string>") {
		t.Fatalf("label isn't Jellytool's:\n%s", b)
	}
}

// A launch agent an older Jellytool wrote under magpie's label becomes
// Jellytool's own, for the program it named.
func TestJellytoolTakesItsLegacyLaunchAgent(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	exe := "/Applications/Jellytool.app/Contents/MacOS/jellytool"
	old := legacyAgent(t, home, exe)
	if err := Refresh(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("the legacy record stayed")
	}
	b, err := os.ReadFile(record())
	if err != nil || !strings.Contains(string(b), "<string>"+exe+"</string>") {
		t.Fatalf("not taken over for %s: %v\n%s", exe, err, b)
	}
	if Enabled() != On {
		t.Fatal("Open at login reads off after the takeover")
	}
}

// One the user switched off under Login Items stays off.
func TestJellytoolLegacyLaunchAgentSwitchedOffStaysOff(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	was := legacyStatus
	t.Cleanup(func() { legacyStatus = was })
	legacyStatus = func(string) int { return smRequiresApproval }
	old := legacyAgent(t, home, "/Applications/Jellytool.app/Contents/MacOS/jellytool")
	if err := Refresh(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("the legacy record stayed")
	}
	if _, err := os.Stat(record()); !os.IsNotExist(err) {
		t.Fatal("a record switched off under Login Items was written on")
	}
}

// magpie's own launch agent is never touched by Jellytool: not taken over,
// and not removed when Jellytool's Open at login goes off (as uninstalling
// does).
func TestJellytoolLeavesMagpiesLaunchAgent(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	old := legacyAgent(t, home, "/Applications/magpie.app/Contents/MacOS/magpie")
	before, _ := os.ReadFile(old)
	if err := Refresh(); err != nil {
		t.Fatal(err)
	}
	if err := Set(true); err != nil {
		t.Fatal(err)
	}
	if err := Set(false); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(old)
	if err != nil || string(after) != string(before) {
		t.Fatalf("magpie's launch agent changed: %v\n%s", err, after)
	}
}

// Turning Jellytool's Open at login off also takes away a legacy record of
// Jellytool's that was never taken over.
func TestJellytoolOffRemovesItsLegacyLaunchAgent(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	old := legacyAgent(t, home, "/Applications/Jellytool.app/Contents/MacOS/jellytool")
	if err := Set(false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("the legacy record stayed")
	}
}

// Turning Open at login on before Jellytool ever took its legacy record
// over (`jellytool autostart on` from a terminal) leaves one record, not
// two that would each open a copy at login.
func TestJellytoolOnRemovesItsLegacyLaunchAgent(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	old := legacyAgent(t, home, "/Applications/Jellytool.app/Contents/MacOS/jellytool")
	if err := enable("/Applications/Jellytool.app/Contents/MacOS/jellytool"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("the legacy record stayed beside Jellytool's own")
	}
	if _, err := os.Stat(record()); err != nil {
		t.Fatal(err)
	}
}
