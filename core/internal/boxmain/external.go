//go:build (linux && !android) || (darwin && !ios) || (windows && amd64 && poros_tun_service)

package boxmain

import (
	"errors"
	"net/netip"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json/badoption"
)

func externalInbound(opts *option.Options, dualDNS bool) (*option.TunInboundOptions, error) {
	var spec *option.TunInboundOptions
	var tag string
	for _, in := range opts.Inbounds {
		if in.Type == C.TypeTun {
			if spec != nil {
				return nil, errors.New("multiple tunnel inbounds")
			}
			spec, _ = in.Options.(*option.TunInboundOptions)
			tag = in.Tag
		}
	}
	if spec == nil || len(spec.Address) != 2 || tag == "" || opts.Route == nil {
		return nil, errors.New("missing tunnel addresses")
	}
	// The system resolver always targets the tunnel peer, even with a custom
	// preset that has no general DNS interception rule.
	peer := netip.PrefixFrom(spec.Address[0].Addr().Next(), 32)
	peers := []*badoption.Prefixable{(*badoption.Prefixable)(&peer)}
	if dualDNS {
		peer6 := netip.PrefixFrom(spec.Address[1].Addr().Next(), 128)
		peers = append(peers, (*badoption.Prefixable)(&peer6))
	}
	dns := option.Rule{Type: C.RuleTypeDefault, DefaultOptions: option.DefaultRule{
		RawDefaultRule: option.RawDefaultRule{Inbound: []string{tag}, IPCIDR: peers, Port: []uint16{53}},
		RuleAction:     option.RuleAction{Action: C.RuleActionTypeHijackDNS},
	}}
	opts.Route.Rules = append([]option.Rule{dns}, opts.Route.Rules...)
	return spec, nil
}
