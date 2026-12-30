package guard

import (
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"log"
	"net/netip"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"PorosCore/internal/winipcfg"

	"golang.org/x/sys/windows"
)

const (
	weightApp      = 15
	weightTun      = 14
	weightLoopback = 13
	weightLANDNS   = 12
	weightLAN      = 11
	weightLink     = 10
	weightDivert   = 9
	weightBlock    = 0
)

const (
	ipProtoIGMP   = 2
	ipProtoTCP    = 6
	ipProtoUDP    = 17
	ipProtoICMPv6 = 58
)

const tamperedMessage = "the kill switch firewall rules were removed (the Base Filtering Engine restarted or another program deleted them)"

const (
	errRPCServerUnavailable  = windows.Errno(1722)
	errEndpointNotRegistered = windows.Errno(1753)
)

var (
	aleLayers     = []windows.GUID{layerALEAuthConnectV4, layerALEAuthRecvAcceptV4, layerALEAuthConnectV6, layerALEAuthRecvAcceptV6}
	forwardLayers = []windows.GUID{layerIPForwardV4, layerIPForwardV6}
	blockLayers   = slices.Concat(aleLayers, forwardLayers)
)

type wfpRule struct {
	name       string
	layers     []windows.GUID
	weight     uint8
	action     uint32
	conditions []fwpmFilterCondition0
}

type tunAdapter struct {
	luid  uint64
	index uint32
}

type wfpBackend struct {
	tunName  string
	scoped   bool
	stop     chan struct{}
	stopOnce sync.Once
	wg       sync.WaitGroup

	// access guards engine and every field below it.
	access         sync.Mutex
	engine         uintptr
	releasePending bool
	provider       windows.GUID
	sublayer       windows.GUID
	blockAll       []uint64
	tuns           []tunAdapter
	tunFilters     []uint64
	// divertFilters are there while the driver of WinDivert is loaded.
	divertFilters []uint64
}

func newBackend() (backend, error) {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return nil, newError(CodePrivilege, "the kill switch needs Poros to run as administrator")
	}
	// A standby guard can open an empty session. No transaction or filters exist until Arm.
	session := fwpmSession0{
		displayData:          displayData("Poros kill switch"),
		flags:                fwpmSessionFlagDynamic,
		txnWaitTimeoutInMSec: 10 * 1000,
	}
	var engine uintptr
	if err := fwpmEngineOpen0(&session, &engine); err != nil {
		switch err {
		case windows.ERROR_ACCESS_DENIED:
			return nil, newError(CodePrivilege, "the filtering engine refused access: %v", err)
		case errEndpointNotRegistered, errRPCServerUnavailable:
			return nil, newError(CodeUnsupported, "the Base Filtering Engine (BFE) service is not running: %v", err)
		}
		return nil, fmt.Errorf("open the filtering engine: %w", err)
	}
	return &wfpBackend{engine: engine, stop: make(chan struct{})}, nil
}

// LocalBlock holds a second dynamic session in the elevated core. Windows removes
// the guard's session when that process dies, before the core can restart it.
type LocalBlock struct {
	stop   chan struct{}
	done   chan struct{}
	mu     sync.Mutex
	active backend
	err    error
}

func ArmLocal(c Config) (*LocalBlock, error) {
	cfg, err := newConfig(c)
	if err != nil {
		return nil, err
	}
	active, err := newBackend()
	if err != nil {
		return nil, err
	}
	events := make(chan Event, 16)
	if _, err = active.Arm(cfg, events); err != nil {
		active.Disarm()
		return nil, err
	}
	return watchLocalBlock(active, events), nil
}

func watchLocalBlock(active backend, events <-chan Event) *LocalBlock {
	b := &LocalBlock{stop: make(chan struct{}), done: make(chan struct{}), active: active}
	go b.watch(events)
	return b
}

func (b *LocalBlock) watch(events <-chan Event) {
	defer close(b.done)
	defer func() { b.err = b.active.Disarm() }()
	for {
		select {
		case <-b.stop:
			return
		case event := <-events:
			if event.Fatal {
				log.Printf("kill switch: local block failed: %s", event.Message)
				return
			}
		}
	}
}

func (b *LocalBlock) Lost() <-chan struct{} { return b.done }

func (b *LocalBlock) Disarm() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.stop != nil {
		close(b.stop)
		<-b.done
		b.stop = nil
	} else if b.err != nil {
		b.err = b.active.Disarm()
	}
	return b.err
}

func (b *wfpBackend) Arm(cfg *config, events chan<- Event) (bool, error) {
	appID, err := selfAppID()
	if err != nil {
		return false, err
	}
	defer fwpmFreeMemory0(unsafe.Pointer(&appID))
	return b.armForApp(cfg, events, appPermit{id: appID})
}

// The caller owns the WFP application ID until the transaction completes.
// The public guard configuration cannot select an executable.
func (b *wfpBackend) armForApp(cfg *config, events chan<- Event, app appPermit) (bool, error) {
	if err := validateAppID(app.id); err != nil {
		return false, err
	}
	var tuns []tunAdapter
	b.tunName = cfg.TunName
	b.scoped = app.user != nil
	if b.tunName != "" {
		var err error
		if tuns, err = findTuns(b.tunName); err != nil {
			return false, err
		}
	}
	if err := b.arm(cfg, tuns, app); err != nil {
		return false, err
	}
	compatible := len(b.divertFilters) > 0
	b.wg.Add(1)
	goSafe(events, func() {
		defer b.wg.Done()
		b.watchdog(events)
	})
	if b.tunName != "" {
		b.wg.Add(1)
		goSafe(events, func() {
			defer b.wg.Done()
			watchInterfaces(b.stop, 5*time.Second, b.recheck)
		})
	}
	return compatible, nil
}

func (b *wfpBackend) arm(cfg *config, tuns []tunAdapter, app appPermit) error {
	b.access.Lock()
	defer b.access.Unlock()
	b.tuns = tuns
	// A service session may only admit its verified worker. A driver
	// loaded by another program must not expand the worker's permissions.
	var divert bool
	if !b.scoped {
		var err error
		divert, err = divertLoaded()
		if err != nil {
			log.Printf("guard: %v", err)
		}
	}
	var pin runtime.Pinner
	defer pin.Unpin()
	err := b.transaction(func() (err error) {
		if err = b.addSublayer(); err != nil {
			return err
		}
		if _, err = b.install(baseRules(cfg, app, &pin)); err != nil {
			return err
		}
		if b.blockAll, err = b.install(blockRules()); err != nil {
			return err
		}
		if b.tunFilters, err = b.install(tunRules(tuns, &pin)); err != nil {
			return err
		}
		if divert {
			b.divertFilters, err = b.install(divertRules(&pin))
		}
		return err
	})
	if err != nil {
		b.closeEngine()
		return fmt.Errorf("install the kill switch rules: %w", err)
	}
	if b.tunName != "" {
		b.logTun()
	}
	return nil
}

func (b *wfpBackend) Disarm() error {
	b.stopOnce.Do(func() { close(b.stop) })
	b.wg.Wait()
	b.access.Lock()
	defer b.access.Unlock()
	return b.closeEngine()
}

// Closing a dynamic session makes the Base Filtering Engine delete every object added through it.
func (b *wfpBackend) closeEngine() error {
	if b.engine == 0 {
		if b.releasePending {
			// A failed close leaves the handle uncertain. Query the unique
			// provider from a fresh session instead of closing that handle twice.
			if err := confirmProviderGone(b.provider); err != nil {
				return err
			}
			b.releasePending = false
		}
		return nil
	}
	handle := b.engine
	b.engine = 0
	if err := fwpmEngineClose0(handle); err != nil {
		b.releasePending = true
		log.Printf("guard: close the filtering engine: %v", err)
		return fmt.Errorf("close the filtering engine: %w", err)
	}
	return nil
}

var errProviderPresent = errors.New("the kill switch provider is still present")

func confirmProviderGone(key windows.GUID) error {
	if key == (windows.GUID{}) {
		return errors.New("the kill switch provider is unknown")
	}
	var engine uintptr
	if err := fwpmEngineOpen0(nil, &engine); err != nil {
		return fmt.Errorf("check kill switch release: %w", err)
	}
	var provider *fwpmProvider0
	err := fwpmProviderGetByKey0(engine, &key, &provider)
	if provider != nil {
		fwpmFreeMemory0(unsafe.Pointer(&provider))
	}
	if closeErr := fwpmEngineClose0(engine); closeErr != nil {
		return fmt.Errorf("close the release check: %w", closeErr)
	}
	switch err {
	case windows.Errno(windows.FWP_E_PROVIDER_NOT_FOUND):
		return nil
	case nil:
		return errProviderPresent
	default:
		return fmt.Errorf("check the kill switch provider: %w", err)
	}
}

func (b *wfpBackend) transaction(fn func() error) error {
	if err := fwpmTransactionBegin0(b.engine); err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	if err := fn(); err != nil {
		_ = fwpmTransactionAbort0(b.engine)
		return err
	}
	if err := fwpmTransactionCommit0(b.engine); err != nil {
		_ = fwpmTransactionAbort0(b.engine)
		return fmt.Errorf("commit transaction: %w", err)
	}
	return nil
}

func (b *wfpBackend) addSublayer() error {
	var err error
	if b.provider, err = windows.GenerateGUID(); err != nil {
		return err
	}
	if b.sublayer, err = windows.GenerateGUID(); err != nil {
		return err
	}
	provider := fwpmProvider0{providerKey: b.provider, displayData: displayData("Poros")}
	if err = fwpmProviderAdd0(b.engine, &provider); err != nil {
		return fmt.Errorf("add provider: %w", err)
	}
	sublayer := fwpmSublayer0{
		subLayerKey: b.sublayer,
		displayData: displayData("Poros kill switch"),
		providerKey: &b.provider,
		weight:      0xFFFF,
	}
	if err = fwpmSubLayerAdd0(b.engine, &sublayer); err != nil {
		return fmt.Errorf("add sublayer: %w", err)
	}
	return nil
}

func (b *wfpBackend) install(rules []wfpRule) ([]uint64, error) {
	var ids []uint64
	for _, rule := range rules {
		for _, layer := range rule.layers {
			id, err := b.addFilter(rule, layer)
			if err != nil {
				return nil, fmt.Errorf("add filter %q: %w", rule.name, err)
			}
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (b *wfpBackend) addFilter(rule wfpRule, layer windows.GUID) (uint64, error) {
	filter := fwpmFilter0{
		displayData: displayData("Poros: " + rule.name),
		providerKey: &b.provider,
		layerKey:    layer,
		subLayerKey: b.sublayer,
		weight:      fwpValue0{typ: fwpUint8, value: uintptr(rule.weight)},
		action:      fwpmAction0{typ: rule.action},
	}
	if len(rule.conditions) > 0 {
		filter.numFilterConditions = uint32(len(rule.conditions))
		filter.filterCondition = &rule.conditions[0]
	}
	var id uint64
	err := fwpmFilterAdd0(b.engine, &filter, &id)
	runtime.KeepAlive(rule.conditions)
	return id, err
}

func (b *wfpBackend) recheck() {
	tuns, err := findTuns(b.tunName)
	if err != nil {
		log.Printf("guard: %v", err)
		return
	}
	if err = b.replaceTuns(tuns); err != nil {
		log.Printf("guard: update the tun permits: %v", err)
	}
}

func (b *wfpBackend) replaceTuns(tuns []tunAdapter) error {
	b.access.Lock()
	defer b.access.Unlock()
	if b.engine == 0 {
		return errors.New("the kill switch session is closed")
	}
	if slices.Equal(tuns, b.tuns) {
		return nil
	}
	var pin runtime.Pinner
	defer pin.Unpin()
	var ids []uint64
	err := b.transaction(func() (err error) {
		if ids, err = b.install(tunRules(tuns, &pin)); err != nil {
			return err
		}
		for _, id := range b.tunFilters {
			if err = fwpmFilterDeleteById0(b.engine, id); err != nil {
				return fmt.Errorf("delete filter %d: %w", id, err)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	b.tuns, b.tunFilters = tuns, ids
	if b.tunName != "" {
		b.logTun()
	}
	return nil
}

func (b *wfpBackend) logTun() {
	if len(b.tuns) == 0 {
		log.Printf("guard: tun %s is absent", b.tunName)
	}
	for _, tun := range b.tuns {
		log.Printf("guard: tun %s is LUID %#x, index %d", b.tunName, tun.luid, tun.index)
	}
}

// recheckDivert follows the driver of WinDivert: a program loads and unloads it whenever it likes.
func (b *wfpBackend) recheckDivert(events chan<- Event) {
	loaded, err := divertLoaded()
	if err != nil {
		log.Printf("guard: %v", err)
		return
	}
	b.access.Lock()
	defer b.access.Unlock()
	if loaded == (len(b.divertFilters) > 0) {
		return
	}
	var pin runtime.Pinner
	defer pin.Unpin()
	var ids []uint64
	err = b.transaction(func() (err error) {
		if loaded {
			ids, err = b.install(divertRules(&pin))
			return err
		}
		for _, id := range b.divertFilters {
			if err = fwpmFilterDeleteById0(b.engine, id); err != nil {
				return fmt.Errorf("delete filter %d: %w", id, err)
			}
		}
		return nil
	})
	if err != nil {
		log.Printf("guard: update the WinDivert permit: %v", err)
		return
	}
	b.divertFilters = ids
	b.tellDivert(events)
}

// tellDivert logs and reports which way the block works from now on.
func (b *wfpBackend) tellDivert(events chan<- Event) {
	event := Event{Code: CodeStrict}
	if len(b.divertFilters) > 0 {
		event.Code = CodeCompatible
		log.Print("guard: WinDivert is loaded, the packets it sends on pass")
	} else {
		log.Print("guard: WinDivert is gone, so is its permit")
	}
	select {
	case events <- event:
	case <-b.stop:
	}
}

func (b *wfpBackend) watchdog(events chan<- Event) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-b.stop:
			return
		case <-ticker.C:
		}
		if err := b.verify(); err != nil {
			log.Printf("guard: %v", err)
			select {
			case events <- Event{Fatal: true, Code: CodeTampered, Message: tamperedMessage}:
			case <-b.stop:
			}
			return
		}
		if !b.scoped {
			b.recheckDivert(events)
		}
	}
}

func (b *wfpBackend) verify() error {
	b.access.Lock()
	defer b.access.Unlock()
	if len(b.blockAll) != len(blockLayers) {
		return fmt.Errorf("guard has %d block filters, want %d", len(b.blockAll), len(blockLayers))
	}
	if b.engine == 0 {
		return errors.New("the kill switch session is closed")
	}
	for i, id := range b.blockAll {
		var filter *fwpmFilter0
		if err := fwpmFilterGetById0(b.engine, id, &filter); err != nil {
			return fmt.Errorf("look up block filter %d: %w", id, err)
		}
		matches := b.matchesBlock(filter, id, blockLayers[i])
		fwpmFreeMemory0(unsafe.Pointer(&filter))
		if !matches {
			return fmt.Errorf("filter %d no longer matches the active block", id)
		}
	}
	return nil
}

// Runtime IDs alone do not describe the owner, layer, or action of a filter.
func (b *wfpBackend) matchesBlock(filter *fwpmFilter0, id uint64, layer windows.GUID) bool {
	return filter != nil && filter.filterID == id &&
		filter.providerKey != nil && *filter.providerKey == b.provider &&
		filter.subLayerKey == b.sublayer && filter.layerKey == layer &&
		filter.flags&fwpmFilterFlagDisabled == 0 &&
		filter.action.typ == fwpActionBlock && filter.numFilterConditions == 0
}

// Matched by alias only: matching the tun's address would also permit a LAN that reuses its range.
func findTuns(name string) ([]tunAdapter, error) {
	rows, err := winipcfg.GetIfTable2Ex(winipcfg.MibIfEntryNormal)
	if err != nil {
		return nil, fmt.Errorf("list network interfaces: %w", err)
	}
	var tuns []tunAdapter
	for i := range rows {
		if isTunAlias(rows[i].Alias(), name) {
			tuns = append(tuns, tunAdapter{luid: uint64(rows[i].InterfaceLUID), index: rows[i].InterfaceIndex})
		}
	}
	slices.SortFunc(tuns, func(a, b tunAdapter) int { return cmp.Compare(a.luid, b.luid) })
	return tuns, nil
}

// Windows names a new adapter "poros-net 2" while a stale instance still holds the plain name.
func isTunAlias(alias, name string) bool {
	if len(alias) < len(name) || !strings.EqualFold(alias[:len(name)], name) {
		return false
	}
	if len(alias) == len(name) {
		return true
	}
	number, ok := strings.CutPrefix(alias[len(name):], " ")
	_, err := strconv.ParseUint(number, 10, 16)
	return ok && err == nil
}

func baseRules(cfg *config, app appPermit, pin *runtime.Pinner) []wfpRule {
	rules := []wfpRule{
		{"permit Poros", aleLayers, weightApp, fwpActionPermit, app.conditions(pin)},
		{"permit loopback", aleLayers, weightLoopback, fwpActionPermit, []fwpmFilterCondition0{
			condition(conditionFlags, fwpMatchFlagsAllSet, fwpUint32, fwpConditionFlagIsLoopback),
		}},
	}
	if cfg.AllowLAN {
		rules = append(rules, lanRules(pin)...)
	}
	return append(rules, linkRules(pin)...)
}

func lanRules(pin *runtime.Pinner) []wfpRule {
	dns := []fwpmFilterCondition0{equal8(conditionIPProtocol, ipProtoTCP), equal8(conditionIPProtocol, ipProtoUDP)}
	for _, port := range lanDNSPorts {
		dns = append(dns, equal16(conditionIPRemotePort, port))
	}
	var rules []wfpRule
	for _, family := range []struct {
		prefixes                 []netip.Prefix
		connect, accept, forward windows.GUID
	}{
		{lanPrefixes4, layerALEAuthConnectV4, layerALEAuthRecvAcceptV4, layerIPForwardV4},
		{lanPrefixes6, layerALEAuthConnectV6, layerALEAuthRecvAcceptV6, layerIPForwardV6},
	} {
		remote := inPrefixes(pin, conditionIPRemoteAddress, family.prefixes)
		rules = append(rules,
			wfpRule{"block DNS to the LAN", []windows.GUID{family.connect}, weightLANDNS, fwpActionBlock, slices.Concat(remote, dns)},
			wfpRule{"permit LAN", []windows.GUID{family.connect, family.accept}, weightLAN, fwpActionPermit, remote},
			wfpRule{"permit forwarding within the LAN", []windows.GUID{family.forward}, weightLAN, fwpActionPermit, slices.Concat(
				inPrefixes(pin, conditionIPSourceAddress, family.prefixes),
				inPrefixes(pin, conditionIPDestinationAddress, family.prefixes),
			)},
		)
	}
	return rules
}

func linkRules(pin *runtime.Pinner) []wfpRule {
	udp := equal8(conditionIPProtocol, ipProtoUDP)
	icmp6 := equal8(conditionIPProtocol, ipProtoICMPv6)
	linkLocal := netip.MustParsePrefix("fe80::/10")
	remoteLinkLocal := inPrefix(pin, conditionIPRemoteAddress, linkLocal)
	localLinkLocal := inPrefix(pin, conditionIPLocalAddress, linkLocal)
	ndp := func(icmpType uint16, extra ...fwpmFilterCondition0) []fwpmFilterCondition0 {
		return append([]fwpmFilterCondition0{icmp6, equal16(conditionICMPType, icmpType), equal16(conditionICMPCode, 0)}, extra...)
	}
	connect4 := []windows.GUID{layerALEAuthConnectV4}
	accept4 := []windows.GUID{layerALEAuthRecvAcceptV4}
	connect6 := []windows.GUID{layerALEAuthConnectV6}
	accept6 := []windows.GUID{layerALEAuthRecvAcceptV6}
	both6 := []windows.GUID{layerALEAuthConnectV6, layerALEAuthRecvAcceptV6}
	return []wfpRule{
		{"permit DHCP", connect4, weightLink, fwpActionPermit, []fwpmFilterCondition0{
			udp, equal16(conditionIPLocalPort, 68), equal16(conditionIPRemotePort, 67), equal32(conditionIPRemoteAddress, 0xffffffff),
		}},
		{"permit DHCP", accept4, weightLink, fwpActionPermit, []fwpmFilterCondition0{
			udp, equal16(conditionIPLocalPort, 68), equal16(conditionIPRemotePort, 67),
		}},
		// Mobile Hotspot's DHCP server; without the LAN address match anything bound to port 67 could reach the internet.
		{"permit DHCP server", connect4, weightLink, fwpActionPermit, slices.Concat(
			[]fwpmFilterCondition0{udp, equal16(conditionIPLocalPort, 67), equal16(conditionIPRemotePort, 68)},
			inPrefixes(pin, conditionIPRemoteAddress, lanPrefixes4),
		)},
		{"permit DHCP server", accept4, weightLink, fwpActionPermit, []fwpmFilterCondition0{
			udp, equal16(conditionIPLocalPort, 67), equal16(conditionIPRemotePort, 68),
		}},
		{"permit DHCPv6", connect6, weightLink, fwpActionPermit, []fwpmFilterCondition0{
			udp,
			equalAddr6(pin, conditionIPRemoteAddress, netip.MustParseAddr("ff02::1:2")),
			equalAddr6(pin, conditionIPRemoteAddress, netip.MustParseAddr("ff05::1:3")),
			equal16(conditionIPRemotePort, 547), localLinkLocal, equal16(conditionIPLocalPort, 546),
		}},
		{"permit DHCPv6", accept6, weightLink, fwpActionPermit, []fwpmFilterCondition0{
			udp, remoteLinkLocal, equal16(conditionIPRemotePort, 547), localLinkLocal, equal16(conditionIPLocalPort, 546),
		}},
		{"permit NDP", connect6, weightLink, fwpActionPermit, ndp(133, equalAddr6(pin, conditionIPRemoteAddress, netip.MustParseAddr("ff02::2")))},
		{"permit NDP", accept6, weightLink, fwpActionPermit, ndp(134, remoteLinkLocal)},
		{"permit NDP", both6, weightLink, fwpActionPermit, ndp(135)},
		{"permit NDP", both6, weightLink, fwpActionPermit, ndp(136)},
		{"permit NDP", accept6, weightLink, fwpActionPermit, ndp(137, remoteLinkLocal)},
		{"permit MLD", connect6, weightLink, fwpActionPermit, []fwpmFilterCondition0{
			icmp6, equal16(conditionICMPType, 130), equal16(conditionICMPType, 131), equal16(conditionICMPType, 132), equal16(conditionICMPType, 143),
		}},
		{"permit IGMP", connect4, weightLink, fwpActionPermit, []fwpmFilterCondition0{equal8(conditionIPProtocol, ipProtoIGMP)}},
	}
}

func blockRules() []wfpRule {
	return []wfpRule{{"block everything else", blockLayers, weightBlock, fwpActionBlock, nil}}
}

func tunRules(tuns []tunAdapter, pin *runtime.Pinner) []wfpRule {
	if len(tuns) == 0 {
		return nil
	}
	var local, from, to []fwpmFilterCondition0
	for _, tun := range tuns {
		local = append(local, condition(conditionIPLocalInterface, fwpMatchEqual, fwpUint64, pinned(pin, tun.luid)))
		from = append(from, equal32(conditionSourceInterfaceIndex, tun.index))
		to = append(to, equal32(conditionDestinationInterfaceIndex, tun.index))
	}
	return []wfpRule{
		{"permit tun", aleLayers, weightTun, fwpActionPermit, local},
		{"permit forwarding from tun", forwardLayers, weightTun, fwpActionPermit, from},
		{"permit forwarding to tun", forwardLayers, weightTun, fwpActionPermit, to},
	}
}

func condition(field windows.GUID, match, typ uint32, value uintptr) fwpmFilterCondition0 {
	return fwpmFilterCondition0{fieldKey: field, matchType: match, conditionValue: fwpValue0{typ: typ, value: value}}
}

func equal8(field windows.GUID, v uint8) fwpmFilterCondition0 {
	return condition(field, fwpMatchEqual, fwpUint8, uintptr(v))
}

func equal16(field windows.GUID, v uint16) fwpmFilterCondition0 {
	return condition(field, fwpMatchEqual, fwpUint16, uintptr(v))
}

func equal32(field windows.GUID, v uint32) fwpmFilterCondition0 {
	return condition(field, fwpMatchEqual, fwpUint32, uintptr(v))
}

func equalAddr6(pin *runtime.Pinner, field windows.GUID, addr netip.Addr) fwpmFilterCondition0 {
	return condition(field, fwpMatchEqual, fwpByteArray16Type, pinned(pin, addr.As16()))
}

func inPrefixes(pin *runtime.Pinner, field windows.GUID, prefixes []netip.Prefix) []fwpmFilterCondition0 {
	conditions := make([]fwpmFilterCondition0, len(prefixes))
	for i, prefix := range prefixes {
		conditions[i] = inPrefix(pin, field, prefix)
	}
	return conditions
}

func inPrefix(pin *runtime.Pinner, field windows.GUID, prefix netip.Prefix) fwpmFilterCondition0 {
	prefix = prefix.Masked()
	if prefix.Addr().Is4() {
		addr := prefix.Addr().As4()
		mask := fwpV4AddrAndMask{addr: binary.BigEndian.Uint32(addr[:]), mask: ^uint32(0) << (32 - prefix.Bits())}
		return condition(field, fwpMatchEqual, fwpV4AddrMask, pinned(pin, mask))
	}
	mask := fwpV6AddrAndMask{addr: prefix.Addr().As16(), prefixLength: uint8(prefix.Bits())}
	return condition(field, fwpMatchEqual, fwpV6AddrMask, pinned(pin, mask))
}

// A condition value reaches WFP as a bare uintptr, which neither keeps its target alive nor follows a stack move.
func pinned[T any](pin *runtime.Pinner, v T) uintptr {
	p := &v
	pin.Pin(p)
	return uintptr(unsafe.Pointer(p))
}

func displayData(name string) fwpmDisplayData0 {
	p, _ := windows.UTF16PtrFromString(name)
	return fwpmDisplayData0{name: p}
}
