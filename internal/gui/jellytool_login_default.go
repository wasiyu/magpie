//go:build !nogui

package gui

import (
	"log"
	"os"
	"path/filepath"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/autostart"
)

// jellytoolLoginMark is written once the default below has been applied. Its
// presence is what keeps a user's own "off" from being turned back on at the
// next launch: the default is a first-run decision, not a value magpie holds
// over the one the user set.
const jellytoolLoginMark = "jellytool-login-default"

// Tests replace these so the default can be checked without a real login item.
var (
	loginEnabled = autostart.Enabled
	loginSet     = autostart.Set
)

// ensureJellytoolLogin turns Open at login on the first time Jellytool runs.
// The gateway every agent points at has to be there from the next login on,
// or the tools come up with no models until the window is opened; other
// builds leave it off, so only Jellytool takes this default.
//
// Nothing is written when the user already has a record (on, or off in
// System Settings › Login Items), when the system refuses the write (the app
// still in the disk image: `autostart.Set` says to move it first), or when
// the mark is already there. A refused write is retried at the next launch
// because the mark is only written after the record is in place.
func ensureJellytoolLogin(root string) error {
	mark := filepath.Join(root, jellytoolLoginMark)
	if _, err := os.Stat(mark); err == nil {
		return nil
	}
	if loginEnabled() == autostart.Off {
		if err := loginSet(true); err != nil {
			// Not fatal: the app runs either way, and the next launch tries
			// again rather than leaving a user who never had the choice
			// without it for good.
			log.Println("open at login: first-run default not applied:", err)
			return nil
		}
	}
	return os.WriteFile(mark, nil, 0o644)
}

func ensureJellytoolLoginDefault() error {
	return ensureJellytoolLogin(appdir.Config())
}
