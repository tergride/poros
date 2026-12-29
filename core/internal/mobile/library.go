package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"PorosCore/config"
	"PorosCore/engine"
	"PorosCore/internal/jsonrpc"
	"github.com/sagernet/sing-box/option"
)

type request struct {
	Action   string                   `json:"action"`
	Kind     string                   `json:"kind"`
	Text     string                   `json:"text"`
	Name     string                   `json:"name"`
	Password string                   `json:"password"`
	ID       string                   `json:"id"`
	Preset   string                   `json:"preset"`
	Edit     *engine.MobilePresetEdit `json:"edit,omitempty"`
	Token    string                   `json:"token"`
	Routing  bool                     `json:"routing"`
}

// Only the action's public data or a stable reason is returned. Errors from a
// provider or parser can include a URL, a key, or part of the imported file.
func (h *Host) Call(data []byte) []byte {
	h.mu.Lock()
	defer h.mu.Unlock()
	var req request
	if h.core == nil || len(data) > 48<<20 || !json.Valid(data) || jsonrpc.DecodeParams(data, &req) != nil {
		return []byte(`{"error":"invalid"}`)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	result, err := h.call(ctx, req)
	if err == nil {
		out, err := json.Marshal(result)
		if err == nil {
			return out
		}
	}
	reason := "failed"
	var rpc *jsonrpc.Error
	if errors.As(err, &rpc) {
		if reasons, ok := rpc.Data.(map[string]string); ok && reasons["reason"] != "" {
			reason = reasons["reason"]
		}
	}
	out, _ := json.Marshal(map[string]string{"error": reason})
	return out
}

// A late action from a replaced screen must not consume a newer preview.
func (h *Host) takePreview(token string) *engine.MobilePreview {
	p := h.preview
	if p == nil || token == "" || p.Token != token {
		return nil
	}
	h.preview = nil
	return p
}

func (h *Host) call(ctx context.Context, r request) (any, error) {
	e := h.core
	switch r.Action {
	case "library":
		return e.MobileLibrary()
	case "preset":
		return e.MobilePreset(r.ID)
	case "savePreset":
		if r.Edit == nil {
			return nil, jsonrpc.Failed(engine.ReasonInvalidValue, "missing preset")
		}
		return e.SaveMobilePreset(*r.Edit)
	case "removePreset":
		if err := e.RemovePreset(r.ID); err != nil {
			return nil, err
		}
	case "preview":
		h.preview = nil
		if r.Kind == "qr" {
			scan, err := e.ReadQR(engine.QRImage{Image: r.Text})
			if err != nil || len(scan.Texts) != 1 {
				return nil, jsonrpc.Failed("bad_picture", "expected one QR code")
			}
			r.Text = scan.Texts[0]
			r.Kind = "text"
		}
		p, err := e.PreviewMobile(ctx, r.Kind, r.Text, r.Name, r.Password, r.ID)
		if err != nil {
			return nil, err
		}
		h.preview = p
		return p, nil
	case "resolveLink":
		p, err := h.preview.ResolveLink(ctx, r.Token, r.Kind)
		if err != nil {
			return nil, err
		}
		h.preview = p
		return p, nil
	case "discard":
		h.takePreview(r.Token)
	case "confirm":
		if err := h.takePreview(r.Token).Confirm(r.Token, r.Routing); err != nil {
			return nil, err
		}
	case "select":
		if err := e.ChooseMobile(r.ID, r.Preset); err != nil {
			return nil, err
		}
	case "remove":
		h.preview = nil
		if err := e.RemoveGroup(r.ID); err != nil {
			return nil, err
		}
	case "backup":
		if strings.TrimSpace(r.Password) == "" {
			return nil, jsonrpc.Failed("backup_password", "password required")
		}
		return e.CreateBackup(engine.BackupParts{Parts: []string{engine.BackupProfiles, engine.BackupRouting}, Password: r.Password})
	case "latency":
		server, err := e.MobileProfile(r.ID)
		if err != nil {
			return nil, err
		}
		if !config.MobileTCP(server) {
			return nil, jsonrpc.Failed("incompatible", "no TCP endpoint")
		}
		start := time.Now()
		d := net.Dialer{Timeout: 5 * time.Second}
		conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(server.Server, strconv.Itoa(server.ServerPort)))
		if err != nil {
			return nil, jsonrpc.Failed("unreachable", "unreachable")
		}
		conn.Close()
		return map[string]int64{"ms": max(time.Since(start).Milliseconds(), 1)}, nil
	default:
		return nil, errors.New("invalid request")
	}
	return struct{}{}, nil
}

// Resolve the first hop before Android installs the tunnel. All later dials
// remain subject to VpnService.protect, with the original TLS identity.
func (h *Host) VPN(approvedServer string) (option.Options, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.core == nil {
		return option.Options{}, errors.New("closed")
	}
	server, preset, err := h.core.MobileConnection(approvedServer)
	if err != nil {
		return option.Options{}, err
	}
	address, err := netip.ParseAddr(server.Server)
	if err != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", server.Server)
		if err != nil || len(ips) == 0 {
			return option.Options{}, errors.New("unresolved")
		}
		address = ips[0].Unmap()
		for _, ip := range ips {
			if ip.Unmap().Is4() {
				address = ip.Unmap()
				break
			}
		}
	}
	return config.MobileConnection(server, preset, address)
}
