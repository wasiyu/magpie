//go:build jellytool

package uninstall

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/library"
)

// Uninstalling Jellytool beside a magpie leaves magpie's Start menu
// shortcut, magpie:// links and install folder record be, and takes
// Jellytool's own MCP servers out of the agents before its program goes.
func TestJellytoolUninstallLeavesMagpiesAndTakesItsServers(t *testing.T) {
	claude := &agent.Agent{ID: "claude", Name: "Claude Code"}
	did := fakes(t, []*agent.Agent{claude}, map[string]bool{"claude": true}, nil)
	removeOwn = func() ([]string, error) {
		*did = append(*did, "own servers")
		return []string{"jellytool-image"}, nil
	}
	r := KeepData(context.Background())
	want := []string{"service", "autostart", "pii", "failover", "disconnect claude", "leftovers", "own servers", "rollouts"}
	if !slices.Equal(*did, want) {
		t.Fatalf("did %q, want %q", *did, want)
	}
	if r.Failed() || !slices.ContainsFunc(r.Agents, func(d Done) bool { return d.What == "jellytool-image (MCP)" }) {
		t.Fatalf("report %+v", r)
	}

	// a server an agent's file couldn't be written for is said, and fails
	// the uninstall as any agent left wired does
	*did = nil
	removeOwn = func() ([]string, error) {
		return []string{"jellytool-image"}, errors.New("jellytool-image (claude): read-only")
	}
	if r := KeepData(context.Background()); !r.Failed() {
		t.Fatalf("a server left in an agent read as done: %+v", r)
	}

	// a library that can't be read is said, and holds nothing back: every
	// try again would fail the same way
	removeOwn = func() ([]string, error) {
		return nil, fmt.Errorf("%w: library.json: invalid character", library.ErrUnreadable)
	}
	r = KeepData(context.Background())
	if r.Failed() || len(r.Kept) != 1 || !strings.Contains(r.Kept[0].Err, "remove it there by hand") {
		t.Fatalf("an unreadable library: %+v", r)
	}
	if !slices.ContainsFunc(r.Says(), func(l string) bool { return strings.HasPrefix(l, "· kept jellytool-image (MCP)") }) {
		t.Fatalf("not said: %q", r.Says())
	}
}
