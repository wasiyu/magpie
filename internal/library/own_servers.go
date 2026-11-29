package library

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/product"
)

// RemoveOwnServers takes Jellytool's own MCP servers (jellytool-image, and
// any other `mcp …` run by a program named jellytool) out of the library
// and out of every agent it gave them to, for uninstalling. Such a server
// runs the Jellytool program, so once Jellytool is gone each agent that has
// it fails to start it on every launch. EnsureImageServer gives it to every
// compatible agent by itself, so the user never chose to keep it there.
// Servers run by anything else, a magpie's included, stay. It returns the
// names taken out; a server an agent's file couldn't be written for is the
// error. magpie keeps its own: its uninstall leaves the Library to the user.
// A library that can't be read is ErrUnreadable: what it gave which agent
// is then unknown, and nothing is taken out.
func RemoveOwnServers() ([]string, error) {
	if !product.Jellytool {
		return nil, nil
	}
	l, err := load()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnreadable, err)
	}
	var names, had []string // the servers, and the agents given one
	for _, s := range l.MCP {
		if s != nil && productServer(s) {
			names = append(names, s.Name)
			had = append(had, s.Agents...)
		}
	}
	var res *Result
	if len(names) > 0 {
		res, err = RemoveServers(names)
	} else {
		// an earlier try took them out of the library but not out of every
		// agent (a file it couldn't write): the library still owes those
		// agents the removal, kept in Applied, and a sync does it again.
		// Without this, trying again found nothing of Jellytool's left and
		// said it was done while the agents kept the entry.
		names, had = owedServers(l)
		if len(names) == 0 {
			return nil, nil
		}
		res, err = change(func(*Library) error { return nil })
	}
	if err != nil {
		return nil, err
	}
	var errs []error
	if res != nil {
		for _, p := range slices.Concat(res.Unremoved, res.Problems) {
			name, ours := strings.CutPrefix(p.What, "mcp:")
			ours = ours && slices.Contains(names, name)
			// an agent given one whose MCP file couldn't be read, or a WSL
			// agent out of reach, still has it
			if !ours && (p.What == "mcp" || p.What == "wsl") && slices.Contains(had, p.Agent) {
				ours, name = true, strings.Join(names, ", ")
			}
			if !ours {
				continue
			}
			who := name
			if p.Agent != "" {
				who += " (" + p.Agent + ")"
			}
			errs = append(errs, errors.New(who+": "+p.Error))
		}
	}
	return names, errors.Join(errs...)
}

// ErrUnreadable is RemoveOwnServers' error for a library it couldn't read.
var ErrUnreadable = errors.New("the library couldn't be read")

// owedServers are the servers the library gave an agent (Applied) and no
// longer has, which a sync takes out of that agent, and those agents.
// After a sync that wrote every file there are none: a removal that
// couldn't be written is what is left. The router's entry isn't a
// library server and isn't one.
func owedServers(l *Library) (names, agents []string) {
	for id, a := range l.Applied {
		if a == nil {
			continue
		}
		for _, name := range a.MCP {
			if name == HubEntry || l.server(name) != nil {
				continue
			}
			if !slices.Contains(names, name) {
				names = append(names, name)
			}
			if !slices.Contains(agents, id) {
				agents = append(agents, id)
			}
		}
	}
	slices.Sort(names)
	return names, agents
}

// productServer is whether s is `mcp …` run by this product's own program
// (jellytool, Jellytool.exe, or the plain name a carried library has), not
// by a magpie, which ownServer also counts.
func productServer(s *Server) bool {
	if s.Remote() || len(s.Args) == 0 || s.Args[0] != "mcp" || s.Command == "" {
		return false
	}
	base := strings.ToLower(s.Command[strings.LastIndexAny(s.Command, `/\`)+1:])
	base = strings.TrimSuffix(base, ".exe")
	return base == product.ID || strings.HasPrefix(base, product.ID+"-")
}
