package autostart

import (
	"bytes"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/product"
)

// label is the product's own, so Jellytool's Open at login never starts,
// rewrites or removes magpie's (or the other way round).
const label = product.LaunchLabel

// legacyLabel is the label Jellytool wrote before it had its own: magpie's.
const legacyLabel = "com.yetone.magpie"

func record() string { return agentFile(label) }

func agentFile(l string) string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "LaunchAgents", l+".plist")
}

// launchd loads no job that names neither its own label nor a program to
// run: a record a write left short of either sits in LaunchAgents, is
// refused, and magpie never opens at login however long the file is there.
var ourLabel = lazyre.New(`<key>Label</key>\s*<string>` + regexp.QuoteMeta(label) + `</string>`)

func enabled() bool {
	b, err := os.ReadFile(record())
	return err == nil && ourLabel.Match(b) && program.Match(b)
}

// What ServiceManagement's statusForLegacyURL: says of a launch agent
// (SMAppServiceStatus). Background Task Management keeps it, by the
// plist's Label, wherever the file is: switched off under Login Items ›
// Allow in the Background, it is requiresApproval, and stays so when the
// plist is written anew, or removed and written again. launchctl
// print-disabled doesn't follow that switch (it went on saying enabled,
// macOS 26.2), so it isn't asked.
const (
	smNotRegistered    = 0
	smEnabled          = 1
	smRequiresApproval = 2
	smNotFound         = 3
	// the system couldn't be asked: before macOS 13, or a build without cgo
	smUnknown = -1
)

// legacyStatus asks the system about the launch agent at path. A var for
// the tests; a build without cgo can't ask.
var legacyStatus = func(path string) int { return smUnknown }

// heldBack: the system says the user switched the launch agent off. Only
// requiresApproval says so; not registered yet, not found, or no answer
// leave the record's own word.
func heldBack() bool { return legacyStatus(record()) == smRequiresApproval }

// a launch agent the system loads at the next login: the app itself, run
// once, not kept alive — quitting magpie quits it until then
func enable(exe string) error {
	p := record()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	if err := edit.WriteAtomic(p, plist(exe)); err != nil {
		return err
	}
	// an older Jellytool's record under magpie's label would open a
	// second copy at login beside this one
	return removeLegacy()
}

// plist is the launch agent for exe. AssociatedBundleIdentifiers names the
// app the program belongs to: without it, System Settings' Login Items
// lists a launch agent under the name on its signature, the developer's
// own (#1512), rather than as magpie with its icon. AbandonProcessGroup: launchd kills
// whatever a job started once the job exits, and a restart to update is
// the job quitting with the shell that opens the new version still
// waiting for it to go — without the key, a magpie opened at login never
// came back from an update.
func plist(exe string) []byte {
	return []byte(fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>%s</string>
	<key>ProgramArguments</key>
	<array><string>%s</string><string>%s</string></array>
	<key>RunAtLoad</key><true/>
	<key>LimitLoadToSessionType</key><string>Aqua</string>
	<key>ProcessType</key><string>Interactive</string>
	<key>AbandonProcessGroup</key><true/>
%s</dict>
</plist>
`, label, html.EscapeString(exe), Arg, associated(exe)))
}

var bundleID = lazyre.New(`<key>CFBundleIdentifier</key>\s*<string>([^<]+)</string>`)

// associated is the AssociatedBundleIdentifiers entry for the app exe sits
// in, read from that app's own Info.plist, so a build with another id
// names its own. A program outside an app, or an app whose Info.plist
// can't be read, has none: the key then names nothing at all.
func associated(exe string) string {
	macos := filepath.Dir(exe)
	if filepath.Base(macos) != "MacOS" {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(filepath.Dir(macos), "Info.plist"))
	if err != nil {
		return ""
	}
	m := bundleID.FindSubmatch(b)
	if m == nil {
		return ""
	}
	return fmt.Sprintf("\t<key>AssociatedBundleIdentifiers</key>\n\t<array><string>%s</string></array>\n", html.EscapeString(html.UnescapeString(string(m[1]))))
}

// with a path in the first string: an empty one names nothing to run, and
// launchd refuses the job
var program = lazyre.New(`<key>ProgramArguments</key>\s*<array><string>([^<]+)</string>`)

// refresh writes a launch agent an older magpie wrote over as this one
// would, for the program it names: the path stays the one the user turned
// it on for, whichever copy of magpie is running now.
func refresh() error {
	if err := takeLegacy(); err != nil {
		return err
	}
	p := record()
	b, err := os.ReadFile(p)
	if err != nil {
		return nil // off: stays off
	}
	m := program.FindSubmatch(b)
	if m == nil {
		return nil // not one magpie wrote
	}
	exe := html.UnescapeString(string(m[1]))
	if associated(exe) == "" && bytes.Contains(b, []byte("<key>AssociatedBundleIdentifiers</key>")) {
		return nil // the app's Info.plist didn't read this time: not a reason to drop its name
	}
	want := plist(exe)
	if bytes.Equal(b, want) {
		return nil
	}
	return edit.WriteAtomic(p, want)
}

func disable() error {
	if err := os.Remove(record()); err != nil && !os.IsNotExist(err) {
		return err
	}
	// an older Jellytool's record under magpie's label, not taken over yet
	return removeLegacy()
}

// removeLegacy removes an older Jellytool's record under magpie's label;
// magpie's own is never touched.
func removeLegacy() error {
	if _, ok := legacyOurs(); !ok {
		return nil
	}
	if err := os.Remove(agentFile(legacyLabel)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// legacyOurs is the program of a launch agent an older Jellytool wrote
// under magpie's label, and whether there is one. Jellytool's executable is
// named jellytool (its Info.plist's CFBundleExecutable); a record running
// any other program is magpie's and is never touched. Always false in
// magpie, whose label that is.
func legacyOurs() (string, bool) {
	if !product.Jellytool {
		return "", false
	}
	b, err := os.ReadFile(agentFile(legacyLabel))
	if err != nil {
		return "", false
	}
	m := program.FindSubmatch(b)
	if m == nil {
		return "", false
	}
	exe := html.UnescapeString(string(m[1]))
	if filepath.Base(exe) != product.ID {
		return "", false
	}
	return exe, true
}

// takeLegacy moves an older Jellytool's record to Jellytool's own label,
// for the program it names. One the user switched off under Login Items
// (requiresApproval) stays off: no record is written for it, as the
// system's switch for the old label doesn't carry to a new one.
func takeLegacy() error {
	exe, ok := legacyOurs()
	if !ok {
		return nil
	}
	_, err := os.Stat(record())
	switch {
	case err == nil:
		// Jellytool's own is there already, and stands
	case !os.IsNotExist(err):
		// it can't be told whether Jellytool's own is there: the legacy
		// record stays, so Open at login isn't lost
		return err
	case legacyStatus(agentFile(legacyLabel)) != smRequiresApproval:
		return enable(exe) // removes the legacy record once written
	}
	return removeLegacy()
}
