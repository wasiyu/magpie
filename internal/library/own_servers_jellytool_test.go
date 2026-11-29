//go:build jellytool

package library

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"
)

// Uninstalling Jellytool takes its own MCP servers out of the library and
// every agent it gave them to: they run the Jellytool program, gone next.
// A magpie's server and the user's own stay, in the library and the agent.
func TestRemoveOwnServersTakesOnlyJellytools(t *testing.T) {
	h := sandbox(t)
	bin := t.TempDir()
	jelly := filepath.Join(bin, "Jellytool.app", "Contents", "MacOS", "jellytool")
	magpie := filepath.Join(bin, "magpie")
	write(t, jelly, "")
	write(t, magpie, "")
	ok(t)(SaveServer("", Server{Name: "jellytool-image", Transport: "stdio", Command: jelly, Args: []string{"mcp", "image"}, Agents: []string{"claude"}}))
	ok(t)(SaveServer("", Server{Name: "magpie-image", Transport: "stdio", Command: magpie, Args: []string{"mcp", "image"}, Agents: []string{"claude"}}))
	ok(t)(SaveServer("", Server{Name: "fs", Transport: "stdio", Command: "npx", Args: []string{"-y", "fs"}, Agents: []string{"claude"}}))
	cj := filepath.Join(h, ".claude.json")
	if s := servers(t, cj, "mcpServers"); s["jellytool-image"] == nil || s["magpie-image"] == nil || s["fs"] == nil {
		t.Fatalf("claude before: %v", s)
	}

	names, err := RemoveOwnServers()
	if err != nil || !slices.Equal(names, []string{"jellytool-image"}) {
		t.Fatalf("removed %v, %v", names, err)
	}
	s := servers(t, cj, "mcpServers")
	if s["jellytool-image"] != nil || s["magpie-image"] == nil || s["fs"] == nil {
		t.Errorf("claude after: %v", s)
	}
	v, _ := Read(nil)
	var left []string
	for _, x := range v.Servers {
		left = append(left, x.Name)
	}
	slices.Sort(left)
	if !slices.Equal(left, []string{"fs", "magpie-image"}) {
		t.Errorf("left in the library: %v", left)
	}

	// nothing of Jellytool's left: nothing to do, no error
	if names, err := RemoveOwnServers(); err != nil || len(names) != 0 {
		t.Errorf("second run: %v, %v", names, err)
	}
}

// An agent given one whose MCP file can't be read still has it: that is
// said, not reported as taken out.
func TestRemoveOwnServersSaysAnAgentItCouldntRead(t *testing.T) {
	h := sandbox(t)
	jelly := filepath.Join(t.TempDir(), "jellytool")
	write(t, jelly, "")
	ok(t)(SaveServer("", Server{Name: "jellytool-image", Transport: "stdio", Command: jelly, Args: []string{"mcp", "image"}, Agents: []string{"claude"}}))
	write(t, filepath.Join(h, ".claude.json"), "{not json")
	names, err := RemoveOwnServers()
	if err == nil || !slices.Equal(names, []string{"jellytool-image"}) {
		t.Fatalf("removed %v, %v: an unreadable agent read as done", names, err)
	}
}

// Trying again after a try that took the server out of the library but
// not out of an agent takes it out of that agent then: the agent still has
// the entry, so it is not done.
func TestRemoveOwnServersAgainFinishesTheAgentLeft(t *testing.T) {
	h := sandbox(t)
	jelly := filepath.Join(t.TempDir(), "jellytool")
	write(t, jelly, "")
	ok(t)(SaveServer("", Server{Name: "jellytool-image", Transport: "stdio", Command: jelly, Args: []string{"mcp", "image"}, Agents: []string{"claude"}}))
	cj := filepath.Join(h, ".claude.json")
	good := read(t, cj)
	write(t, cj, "{not json")
	if _, err := RemoveOwnServers(); err == nil {
		t.Fatal("the unreadable agent read as done")
	}
	write(t, cj, good) // the file readable again, the entry still in it
	if s := servers(t, cj, "mcpServers"); s["jellytool-image"] == nil {
		t.Fatalf("fixture: %v", s)
	}
	names, err := RemoveOwnServers()
	if err != nil || !slices.Equal(names, []string{"jellytool-image"}) {
		t.Fatalf("second try: %v, %v", names, err)
	}
	if s := servers(t, cj, "mcpServers"); s["jellytool-image"] != nil {
		t.Errorf("the agent kept it: %v", s)
	}
	if names, err := RemoveOwnServers(); err != nil || len(names) != 0 {
		t.Errorf("third try: %v, %v", names, err)
	}
}

// A library that can't be read is ErrUnreadable, with nothing taken out.
func TestRemoveOwnServersUnreadableLibrary(t *testing.T) {
	sandbox(t)
	write(t, path(), "{not json")
	names, err := RemoveOwnServers()
	if !errors.Is(err, ErrUnreadable) || len(names) != 0 {
		t.Fatalf("got %v, %v", names, err)
	}
}
