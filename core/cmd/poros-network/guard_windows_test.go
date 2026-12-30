//go:build windows && amd64 && poros_tun_service

package main

import (
	"encoding/binary"
	"errors"
	"net"
	"testing"
	"time"

	"PorosCore/internal/network"
	"PorosCore/internal/tunpkg"
	"golang.org/x/sys/windows"
)

func TestGuardPipeAllowsOnlyOneWindowAndAnAdapter(t *testing.T) {
	id := tunpkg.WindowID{PID: 7, Created: 6}
	guid := windows.GUID{Data1: 1}
	for _, tt := range []struct {
		cmd          guardCommand
		first, later bool
	}{
		{guardCommand{Action: guardJoin, Window: id}, true, false},
		{guardCommand{Action: guardJoin, Window: tunpkg.WindowID{PID: 7}}, false, false},
		{guardCommand{Action: guardJoin, Window: id, Interface: guid}, false, false},
		{guardCommand{Action: guardTunnel, Interface: guid}, false, true},
		{guardCommand{Action: guardTunnel}, false, true},
		{guardCommand{Action: guardTunnel, Window: id}, false, false},
		{guardCommand{Action: guardStop, Window: id}, false, false},
		{guardCommand{Action: guardStop}, false, true},
		{guardCommand{Action: guardCheck, Interface: guid}, false, false},
		{guardCommand{Action: guardCheck}, false, true},
		{guardCommand{Action: 99}, false, false},
	} {
		if tt.cmd.valid(true) != tt.first || tt.cmd.valid(false) != tt.later {
			t.Fatalf("invalid state for %+v", tt.cmd)
		}
	}
}

func TestGuardPipeRequiresPositiveConfirmation(t *testing.T) {
	for _, tt := range []struct {
		answer byte
		want   error
	}{{guardOK, nil}, {guardBusy, network.ErrBusy}, {guardFailed, network.ErrService}, {0xff, network.ErrService}} {
		client, server := net.Pipe()
		done := make(chan error, 1)
		go func() {
			defer server.Close()
			var request guardCommand
			if err := binary.Read(server, binary.LittleEndian, &request); err != nil {
				done <- err
				return
			}
			if !request.valid(false) || request.Action != guardCheck {
				done <- network.ErrProtocol
				return
			}
			_, err := server.Write([]byte{tt.answer})
			done <- err
		}()
		link := secondary{conn: client}
		err := link.verify()
		client.Close()
		if e := <-done; e != nil || !errors.Is(err, tt.want) {
			t.Fatalf("got %v, %v", e, err)
		}
	}
}

func TestProtectionCannotBeRemovedByAnOldLinkOrBeforeTunnelCleanup(t *testing.T) {
	p := new(protection)
	old := &guardLease{owner: p, lost: make(chan struct{})}
	p.link = old
	l := &lease{owner: p, protection: old}
	p.tunnel = l
	if !errors.Is(old.Disarm(), network.ErrBusy) || !p.busy() {
		t.Fatal("guard removed before tunnel cleanup")
	}
	p.invalidate()
	select {
	case <-old.Lost():
	case <-time.After(time.Second):
		t.Fatal("lost guard did not notify the worker")
	}
	if p.check(l) == nil || p.allow(l) == nil {
		t.Fatal("old protection allowed activation")
	}
	p.released(&lease{})
	if !p.busy() {
		t.Fatal("stale release closed a live tunnel")
	}
	if err := p.clear(l); err != nil {
		t.Fatal(err)
	}
	p.released(l)
	p.link = &guardLease{owner: p, lost: make(chan struct{})}
	if !errors.Is(old.Disarm(), network.ErrCleanup) || p.link == nil {
		t.Fatal("an old link removed a newer block")
	}
}

func TestGuardRejectsAnUnverifiedOwner(t *testing.T) {
	if systemImage(windows.CurrentProcess()) {
		t.Fatal("test process accepted as the service")
	}
	c, other := net.Pipe()
	defer c.Close()
	defer other.Close()
	if verifiedService(c) {
		t.Fatal("unverified client accepted")
	}
}
