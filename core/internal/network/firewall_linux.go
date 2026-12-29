//go:build linux && !android

package network

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"time"

	"github.com/sagernet/nftables"
	"github.com/sagernet/nftables/expr"
	"golang.org/x/sys/unix"
)

// NFT_TABLE_F_OWNER ties the entire transaction to the helper's netlink
// socket. Even SIGKILL releases the block without a second privileged agent.
const (
	ownerFlag  = 2
	guardTable = "poros_guard"
)

type firewall struct {
	conn  *nftables.Conn
	chain *nftables.Chain
	mark  uint32
	uid   uint32
}

func blockTraffic(uid uint32) (*firewall, error) {
	c, err := nftables.New(nftables.AsLasting())
	if err != nil {
		return nil, err
	}
	var raw [4]byte
	rand.Read(raw[:])
	f := &firewall{conn: c, uid: uid, mark: binary.NativeEndian.Uint32(raw[:]) | 1}
	table := c.CreateTable(&nftables.Table{Family: nftables.TableFamilyINet, Name: guardTable, Flags: ownerFlag})
	drop := nftables.ChainPolicyDrop
	c.AddChain(&nftables.Chain{Name: "forward", Table: table, Type: nftables.ChainTypeFilter, Hooknum: nftables.ChainHookForward, Priority: nftables.ChainPriorityRef(100), Policy: &drop})
	f.chain = c.AddChain(&nftables.Chain{Name: "egress", Table: table, Type: nftables.ChainTypeFilter, Hooknum: nftables.ChainHookPostrouting, Priority: nftables.ChainPriorityRef(150), Policy: &drop})
	if err = f.rules(0); err != nil {
		c.CloseLasting()
		return nil, err
	}
	return f, nil
}

func (f *firewall) release() error {
	if err := f.conn.CloseLasting(); err != nil {
		return err
	}
	// The kernel may finish removing the owner table after the socket closes.
	deadline := time.Now().Add(time.Second)
	for {
		_, err := f.conn.ListTableOfFamily(guardTable, nftables.TableFamilyINet)
		if errors.Is(err, unix.ENOENT) {
			return nil
		}
		if err != nil {
			return err
		}
		if time.Now().After(deadline) {
			return errors.New("system guard table still present")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (f *firewall) rules(index int) error {
	c := f.conn
	c.FlushChain(f.chain)
	match := func(key expr.MetaKey, value uint32) []expr.Any {
		return []expr.Any{&expr.Meta{Key: key, Register: 1}, &expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: binary.NativeEndian.AppendUint32(nil, value)}}
	}
	accept := func(conditions []expr.Any) {
		c.AddRule(&nftables.Rule{Table: f.chain.Table, Chain: f.chain, Exprs: append(conditions, &expr.Verdict{Kind: expr.VerdictAccept})})
	}
	accept(match(expr.MetaKeyOIF, 1))
	if index > 1 {
		accept(match(expr.MetaKeyOIF, uint32(index)))
	}
	accept(append(match(expr.MetaKeyMARK, f.mark), match(expr.MetaKeySKUID, f.uid)...))
	// Keep local devices reachable with the same exceptions as the desktop
	// guard. DNS to the LAN can be forwarded outside the tunnel.
	for _, proto := range []byte{unix.IPPROTO_TCP, unix.IPPROTO_UDP} {
		for _, port := range []uint16{53, 853} {
			c.AddRule(&nftables.Rule{Table: f.chain.Table, Chain: f.chain, Exprs: []expr.Any{
				&expr.Meta{Key: expr.MetaKeyL4PROTO, Register: 1},
				&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte{proto}},
				&expr.Payload{DestRegister: 1, Base: expr.PayloadBaseTransportHeader, Offset: 2, Len: 2},
				&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: binary.BigEndian.AppendUint16(nil, port)},
				&expr.Verdict{Kind: expr.VerdictDrop},
			}})
		}
	}
	for _, s := range []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16", "224.0.0.0/4", "255.255.255.255/32", "fe80::/10", "fc00::/7", "ff00::/8"} {
		p := netip.MustParsePrefix(s)
		family, offset := byte(unix.NFPROTO_IPV4), uint32(16)
		if p.Addr().Is6() {
			family, offset = unix.NFPROTO_IPV6, 24
		}
		mask := net.CIDRMask(p.Bits(), p.Addr().BitLen())
		size := uint32(len(mask))
		accept([]expr.Any{
			&expr.Meta{Key: expr.MetaKeyNFPROTO, Register: 1},
			&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte{family}},
			&expr.Payload{DestRegister: 1, Base: expr.PayloadBaseNetworkHeader, Offset: offset, Len: size},
			&expr.Bitwise{SourceRegister: 1, DestRegister: 1, Len: size, Mask: mask, Xor: make([]byte, size)},
			&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: p.Addr().AsSlice()},
		})
	}
	return c.Flush()
}

func (f *firewall) allowLink(name string, u *rollback) error {
	link, err := net.InterfaceByName(name)
	if err != nil {
		return err
	}
	if err = f.rules(link.Index); err != nil {
		return err
	}
	u.add(func() error { return f.rules(0) })
	return nil
}

// The only descriptor operation is marking a TCP or UDP socket of this
// unprivileged user. No route, mark value or arbitrary option comes from IPC.
func (f *firewall) protect(c *net.UnixConn) error {
	fd, err := receive(c)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	var st unix.Stat_t
	domain, err := unix.GetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_DOMAIN)
	if err != nil || (domain != unix.AF_INET && domain != unix.AF_INET6) || unix.Fstat(fd, &st) != nil || st.Uid != f.uid {
		return errors.New("invalid socket owner or domain")
	}
	protocol, err := unix.GetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_PROTOCOL)
	if err != nil || (protocol != unix.IPPROTO_TCP && protocol != unix.IPPROTO_UDP) {
		return errors.New("invalid socket protocol")
	}
	if err = unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_MARK, int(f.mark)); err != nil {
		return err
	}
	_, err = c.Write([]byte{1})
	return err
}
