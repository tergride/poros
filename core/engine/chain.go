package engine

import (
	"fmt"

	"github.com/sagernet/bbolt"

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

// serverWithLinks reads what a server connects with, as resolveServer gives it, in one transaction.
func (e *Engine) serverWithLinks(id string) (p profile.Profile, links []profile.Profile, found bool, err error) {
	err = e.db.View(func(tx *bbolt.Tx) error {
		store, err := loadServers(tx)
		if err != nil {
			return err
		}
		p, links, found, err = resolveServer(store, id)
		return err
	})
	return p, links, found, err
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
