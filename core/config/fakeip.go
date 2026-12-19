package config

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/miekg/dns"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json/badoption"
	"golang.org/x/net/idna"
)

// FakeIPExceptions are names that get real addresses. Without dedicated servers they use the direct DNS.
type FakeIPExceptions struct {
	Domains  []string
	Suffixes []string
	Servers  []netip.Addr
}

// FakeIPProblem identifies the invalid line without including private names or addresses.
type FakeIPProblem struct {
	Line      int
	Server    bool
	Duplicate bool
}

// ParseFakeIPExceptions reads exact names and "*.name" (the name itself and every subdomain).
func ParseFakeIPExceptions(text string, custom bool, servers string) (FakeIPExceptions, *FakeIPProblem) {
	var result FakeIPExceptions
	seen := make(map[string]bool)
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		name, suffix := strings.CutPrefix(line, "*.")
		name, err := idna.Lookup.ToASCII(strings.TrimSuffix(name, "."))
		if err != nil || len(name) > 253 || isIP(name) || slices.ContainsFunc(strings.Split(name, "."), func(label string) bool {
			return label == "" || len(label) > 63
		}) {
			return FakeIPExceptions{}, &FakeIPProblem{Line: i + 1}
		}
		key := name
		if suffix {
			key = "*." + name
			result.Suffixes = append(result.Suffixes, name)
		} else {
			result.Domains = append(result.Domains, name)
		}
		if seen[key] {
			return FakeIPExceptions{}, &FakeIPProblem{Line: i + 1, Duplicate: true}
		}
		seen[key] = true
	}
	if !custom {
		return result, nil
	}
	for i, line := range strings.Split(servers, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		addr, err := netip.ParseAddr(line)
		if err != nil || addr.Zone() != "" {
			return FakeIPExceptions{}, &FakeIPProblem{Line: i + 1, Server: true}
		}
		addr = addr.Unmap()
		if slices.Contains(result.Servers, addr) {
			return FakeIPExceptions{}, &FakeIPProblem{Line: i + 1, Server: true, Duplicate: true}
		}
		result.Servers = append(result.Servers, addr)
	}
	if len(result.Servers) == 0 {
		return FakeIPExceptions{}, &FakeIPProblem{Server: true}
	}
	return result, nil
}

// exceptionMatch keeps the first matching rule's priority. DNS cannot tell the port, process or address
// of the future connection. A possible block or proxy therefore wins, but only a certain direct rule
// can override a later restriction. A default block needs an explicit direct match too.
func (e FakeIPExceptions) exceptionMatch(preset Preset) (option.DNSRule, bool) {
	if len(e.Domains)+len(e.Suffixes) == 0 {
		return option.DNSRule{}, false
	}
	names := option.DNSRule{Type: C.RuleTypeDefault, DefaultOptions: option.DefaultDNSRule{
		RawDefaultDNSRule: option.RawDefaultDNSRule{Domain: e.Domains, DomainSuffix: e.Suffixes},
	}}
	// Fold the rules from last to first. A direct name adds to the eligible set, a protected one subtracts.
	allow := preset.DefaultOutbound != OutboundBlock
	var filter option.DNSRule
	for i := len(preset.Rules) - 1; i >= 0; i-- {
		r := preset.Rules[i]
		if r.Action == ActionHijackDNS {
			continue
		}
		direct := r.Action == ActionRoute && r.Outbound == OutboundDirect
		if filter.Type == "" && direct == allow {
			continue
		}
		domain := Rule{Domain: r.Domain, DomainSuffix: r.DomainSuffix, DomainKeyword: r.DomainKeyword, DomainRegex: r.DomainRegex}
		domainCount := domain.destinations()
		mixed := len(r.conditions()) != domainCount
		if direct && mixed {
			continue
		}
		// Inverting a conjunction with an unknown condition can match any name.
		if domainCount == 0 || (mixed && r.Invert) {
			filter, allow = option.DNSRule{}, false
			continue
		}
		domain.Invert = r.Invert
		if !direct {
			domain.Invert = !domain.Invert
		}
		match, _ := dnsRule(domain, option.DNSRuleAction{})
		if filter.Type == "" {
			filter = match
			continue
		}
		mode := C.LogicalTypeAnd
		if direct {
			mode = C.LogicalTypeOr
		}
		if filter.Type != C.RuleTypeLogical || filter.LogicalOptions.Mode != mode || filter.LogicalOptions.Invert {
			filter = option.DNSRule{Type: C.RuleTypeLogical, LogicalOptions: option.LogicalDNSRule{
				RawLogicalDNSRule: option.RawLogicalDNSRule{Mode: mode, Rules: []option.DNSRule{filter}},
			}}
		}
		filter.LogicalOptions.Rules = append(filter.LogicalOptions.Rules, match)
	}
	if filter.Type == "" {
		return names, allow
	}
	return option.DNSRule{Type: C.RuleTypeLogical, LogicalOptions: option.LogicalDNSRule{
		RawLogicalDNSRule: option.RawLogicalDNSRule{Mode: C.LogicalTypeAnd, Rules: []option.DNSRule{names, filter}},
	}}, true
}

// Every query type, including SRV, uses the same servers. Only a transport failure or a temporary
// DNS error should move on to the next server. The last route is terminal even if that server fails.
func addFakeIPExceptions(in Input, preset Preset, servers []option.DNSServerOptions, rules []option.DNSRule) ([]option.DNSServerOptions, []option.DNSRule) {
	exceptions := in.DNS.Exceptions
	match, ok := exceptions.exceptionMatch(preset)
	if !ok {
		return servers, rules
	}
	if !in.DisableIPv6 {
		rules = append(rules, withoutIPv6(noAddresses(), match))
	}
	add := func(action option.DNSRuleAction) {
		rule := match
		if rule.Type == C.RuleTypeLogical {
			rule.LogicalOptions.DNSRuleAction = action
		} else {
			rule.DefaultOptions.DNSRuleAction = action
		}
		rules = append(rules, rule)
	}
	last := TagDNSDirect
	for i, addr := range exceptions.Servers {
		last = fmt.Sprintf("dns-exception-%d", i+1)
		servers = append(servers, option.DNSServerOptions{Type: C.DNSTypeUDP, Tag: last, Options: &option.RemoteDNSServerOptions{
			DNSServerAddressOptions: option.DNSServerAddressOptions{Server: addr.String()},
		}})
		if i == len(exceptions.Servers)-1 {
			break
		}
		evaluate := option.DNSEvaluateActionOptions{Server: last}
		evaluate.Timeout = badoption.Duration(in.DNS.Timeout / time.Duration(len(exceptions.Servers)))
		add(option.DNSRuleAction{Action: C.RuleActionTypeEvaluate, EvaluateOptions: evaluate})
		for _, code := range []int{dns.RcodeSuccess, dns.RcodeNameError} {
			rcode := option.DNSRCode(code)
			rules = append(rules, option.DNSRule{Type: C.RuleTypeDefault, DefaultOptions: option.DefaultDNSRule{
				RawDefaultDNSRule: option.RawDefaultDNSRule{
					MatchResponse: &option.DNSRuleMatchResponse{Enabled: true}, ResponseRcode: &rcode,
				},
				DNSRuleAction: option.DNSRuleAction{Action: C.RuleActionTypeRespond},
			}})
		}
	}
	add(option.DNSRuleAction{Action: C.RuleActionTypeRoute, RouteOptions: option.DNSRouteActionOptions{Server: last}})
	return servers, rules
}
