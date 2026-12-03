//go:build !nogui

package gui

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/autostart"
)

// The first run turns Open at login on, and only the first one: a user who
// turns it off afterwards keeps it off.
func TestJellytoolLoginDefaultAppliesOnce(t *testing.T) {
	root := t.TempDir()
	var set []bool
	wasEnabled, wasSet := loginEnabled, loginSet
	loginEnabled = func() autostart.State { return autostart.Off }
	loginSet = func(on bool) error { set = append(set, on); return nil }
	t.Cleanup(func() { loginEnabled, loginSet = wasEnabled, wasSet })

	if err := ensureJellytoolLogin(root); err != nil {
		t.Fatalf("first run: %v", err)
	}
	if got := len(set); got != 1 || set[0] != true {
		t.Fatalf("first run turned login on %v, want one true", set)
	}
	if _, err := os.Stat(filepath.Join(root, jellytoolLoginMark)); err != nil {
		t.Fatalf("mark not written: %v", err)
	}

	// The user turns it off; the next launch must leave that alone.
	loginEnabled = func() autostart.State { return autostart.Off }
	if err := ensureJellytoolLogin(root); err != nil {
		t.Fatalf("second run: %v", err)
	}
	if len(set) != 1 {
		t.Fatalf("second run wrote login again: %v", set)
	}
}

// A record the user already has is never rewritten, whichever it is.
func TestJellytoolLoginDefaultLeavesARecordAlone(t *testing.T) {
	for _, st := range []autostart.State{autostart.On, autostart.NeedsAllowing} {
		root := t.TempDir()
		var set []bool
		wasEnabled, wasSet := loginEnabled, loginSet
		loginEnabled = func() autostart.State { return st }
		loginSet = func(on bool) error { set = append(set, on); return nil }
		t.Cleanup(func() { loginEnabled, loginSet = wasEnabled, wasSet })

		if err := ensureJellytoolLogin(root); err != nil {
			t.Fatalf("%s: %v", st, err)
		}
		if len(set) != 0 {
			t.Fatalf("%s: wrote login %v, want none", st, set)
		}
		if _, err := os.Stat(filepath.Join(root, jellytoolLoginMark)); err != nil {
			t.Fatalf("%s: mark not written: %v", st, err)
		}
	}
}

// A refused write (the app still in the disk image, on the Mac) leaves no
// mark, so the next launch tries again instead of never offering it.
func TestJellytoolLoginDefaultRetriesARefusedWrite(t *testing.T) {
	root := t.TempDir()
	calls := 0
	wasEnabled, wasSet := loginEnabled, loginSet
	loginEnabled = func() autostart.State { return autostart.Off }
	loginSet = func(bool) error { calls++; return errors.New("move the app to Applications first") }
	t.Cleanup(func() { loginEnabled, loginSet = wasEnabled, wasSet })

	if err := ensureJellytoolLogin(root); err != nil {
		t.Fatalf("a refused write is not an error here: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, jellytoolLoginMark)); err == nil {
		t.Fatal("mark written although the record was refused")
	}

	loginSet = func(bool) error { calls++; return nil }
	if err := ensureJellytoolLogin(root); err != nil {
		t.Fatalf("second run: %v", err)
	}
	if calls != 2 {
		t.Fatalf("login written %d times, want 2 (the second run tries again)", calls)
	}
	if _, err := os.Stat(filepath.Join(root, jellytoolLoginMark)); err != nil {
		t.Fatalf("mark not written after the retry: %v", err)
	}
}
