package engine

import (
	"fmt"
	"slices"

	"PorosCore/internal/jsonrpc"
	"PorosCore/profile"
)

// missingLink is a server of a chain that is no longer in its group.
type missingLink string

func (m missingLink) Error() string {
	return fmt.Sprintf("the server %q of the chain is no longer in its group", string(m))
}

// lostSecrets is the failure of a server whose secrets were saved on another computer.
func lostSecrets(name string) error {
	return failure(ReasonSecretsLost, "%s was saved on another computer, and its secrets cannot be read here", name)
}

type serverRoute struct {
	server profile.Profile
	links  []profile.Profile
	ids    []string
}

func (e *Engine) serverWithLinks(id string) (route serverRoute, found bool, err error) {
	err = e.db.View(func(tx *profileTx) error {
		route, found, err = readServerRoute(tx, id)
		return err
	})
	return route, found, err
}

// Keep the IDs from the same catalog as the profiles. The chain can change while a login is pending.
func readServerRoute(tx *profileTx, id string) (route serverRoute, found bool, err error) {
	store, err := loadServers(tx)
	if err != nil {
		return route, false, err
	}
	g, i := store.locate(id)
	if g < 0 {
		return route, false, nil
	}
	group := &store.groups[g]
	record := &store.servers[group.ID][i]
	route.server, route.links, err = store.resolveServer(serverTarget{group, record})
	if err == nil {
		route.ids = []string{id}
		if chain := record.Profile.Chain; chain != nil {
			route.ids = append(route.ids, chain.Servers...)
		}
		for _, proxy := range []string{group.Settings.FrontProxy, group.Settings.LandingProxy} {
			if proxy != "" {
				route.ids = append(route.ids, proxy)
			}
		}
	}
	return route, true, err
}

// checkChain refuses a chain through a server that is gone, through itself, or through a server that is no server
// of its own: another chain or Direct.
func checkChain(s *serverStore, id string, p profile.Profile) error {
	switch problem := chainProblem(s, id, p); {
	case problem == nil:
		return nil
	case problem.Reason == profile.ProblemChainGone:
		return serverNotFound(problem.Value)
	default:
		return jsonrpc.Failed(ReasonInvalidValue, "%s", problem.Text)
	}
}

// chainProblem is why a chain cannot go through its servers, nil when it can; a server that is gone is its Value.
func chainProblem(s *serverStore, id string, p profile.Profile) *profile.Problem {
	// A referenced server must remain a valid hop when its protocol changes in the editor.
	if id != "" && (p.Type == profile.TypeChain || p.Type == profile.TypeDirect) && s.usedAsHop(id) {
		if p.Type == profile.TypeDirect {
			return profile.NewProblem(profile.ProblemChainDirect, "a server used in a chain cannot be Direct").In("chain.servers")
		}
		return profile.NewProblem(profile.ProblemChainInChain, "a chain cannot go through another chain").In("chain.servers")
	}
	if p.Type != profile.TypeChain {
		return nil
	}
	for _, linkID := range p.Chain.Servers {
		if linkID == id && id != "" {
			return profile.NewProblem(profile.ProblemChainSelf, "a chain cannot go through itself").In("chain.servers")
		}
		g, i := s.locate(linkID)
		if g < 0 {
			return profile.NewProblem(profile.ProblemChainGone, "there is no server %q", linkID).In("chain.servers").About(linkID)
		}
		switch s.servers[s.groups[g].ID][i].Profile.Type {
		case profile.TypeChain:
			return profile.NewProblem(profile.ProblemChainInChain, "a chain cannot go through another chain").In("chain.servers")
		case profile.TypeDirect:
			return profile.NewProblem(profile.ProblemChainDirect, "a chain goes through servers, and Direct is none").In("chain.servers")
		}
	}
	return nil
}

func (s *serverStore) usedAsHop(id string) bool {
	for _, group := range s.groups {
		if group.Settings.FrontProxy == id || group.Settings.LandingProxy == id {
			return true
		}
		for _, r := range s.servers[group.ID] {
			if r.ID != id && r.Profile.Chain != nil && slices.Contains(r.Profile.Chain.Servers, id) {
				return true
			}
		}
	}
	return false
}

// checkCustom has sing-box read a custom outbound in a connection of its own, as a start would.
func checkCustom(p profile.Profile) error {
	if p.Type != profile.TypeCustom {
		return nil
	}
	if err := checkBuild(p, nil, false); err != nil {
		return jsonrpc.Failed(ReasonInvalidValue, "sing-box refuses the custom outbound: %v", err)
	}
	return nil
}
