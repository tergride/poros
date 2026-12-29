package boxmain

import (
	"errors"
	"testing"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/option"
	tun "github.com/sagernet/sing-tun"
	"github.com/sagernet/sing/service"
)

func TestTunnelRegistration(t *testing.T) {
	open := func(tun.Options) (tun.Tun, error) {
		t.Fatal("registration tried to open a device")
		return nil, nil
	}
	ctx := newBoxContext()
	if err := RegisterTunnel(t.Context(), "tun0", open); err == nil {
		t.Fatal("accepted a missing inbound registry")
	}
	if err := RegisterTunnel(ctx, "", open); err == nil {
		t.Fatal("accepted an unnamed tunnel")
	}
	if err := RegisterTunnel(ctx, "tun0", nil); err == nil {
		t.Fatal("accepted a missing device opener")
	}
	if err := RegisterTunnel(ctx, "tun0", open); err != nil {
		t.Fatal(err)
	}
	if service.FromContext[adapter.PlatformInterface](ctx) != nil {
		t.Fatal("the external platform escaped the tunnel inbound")
	}
}

func TestTunnelOwnership(t *testing.T) {
	openErr := errors.New("device unavailable")
	device := &tun.FrameTun{}
	calls := 0
	platform := &tunnelPlatform{name: "tun0", open: func(tun.Options) (tun.Tun, error) {
		calls++
		if calls == 1 {
			return nil, openErr
		}
		if calls == 2 {
			return nil, nil
		}
		return device, nil
	}}
	open := func(options *tun.Options) (tun.Tun, error) {
		return platform.OpenInterface(options, option.TunPlatformOptions{})
	}
	for _, request := range []*tun.Options{
		nil, {Name: "other"}, {Name: "tun0", AutoRoute: true}, {Name: "tun0", StrictRoute: true},
		{Name: "tun0", FileDescriptor: 4},
	} {
		if _, err := open(request); err == nil || calls != 0 {
			t.Fatalf("invalid request reached the opener: %+v", request)
		}
	}
	request := &tun.Options{Name: "tun0"}
	if _, err := open(request); !errors.Is(err, openErr) {
		t.Fatalf("lost device failure: %v", err)
	}
	if _, err := open(request); err == nil {
		t.Fatal("accepted a missing device")
	}
	if got, err := open(request); got != device || err != nil {
		t.Fatalf("failed to retry after an unsuccessful open: %v", err)
	}
	if _, err := open(request); err == nil || calls != 3 {
		t.Fatal("device was claimed twice")
	}
}

func TestConcurrentTunnelClaims(t *testing.T) {
	platform := &tunnelPlatform{name: "tun0", open: func(tun.Options) (tun.Tun, error) {
		return &tun.FrameTun{}, nil
	}}
	start := make(chan struct{})
	results := make(chan error, 16)
	for range cap(results) {
		go func() {
			<-start
			_, err := platform.OpenInterface(&tun.Options{Name: "tun0"}, option.TunPlatformOptions{})
			results <- err
		}()
	}
	close(start)
	owners := 0
	for range cap(results) {
		if <-results == nil {
			owners++
		}
	}
	if owners != 1 {
		t.Fatalf("got %d owners for one device", owners)
	}
}
