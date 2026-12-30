//go:build windows && amd64 && poros_tun_service

package main

import (
	"testing"

	"PorosCore/internal/tunpkg"
	"golang.org/x/sys/windows/svc"
)

func TestServiceRejectsUnknownStartModes(t *testing.T) {
	for _, args := range [][]string{nil, {"other"}, {tunpkg.ServiceName, "check"}, {tunpkg.ServiceName, tunpkg.ProbeArgument(), "extra"}} {
		changes := make(chan svc.Status, 2)
		specific, code := new(service).Execute(args, nil, changes)
		if !specific || code != 1 {
			t.Fatal("unexpected argument accepted")
		}
	}
}

func TestInstallationProbeReportsReadinessUntilStop(t *testing.T) {
	controls := make(chan svc.ChangeRequest, 2)
	controls <- svc.ChangeRequest{Cmd: svc.Interrogate}
	controls <- svc.ChangeRequest{Cmd: svc.Stop}
	changes := make(chan svc.Status, 3)
	specific, code := confirmStartup(controls, changes)
	if specific || code != 0 || len(changes) != 3 {
		t.Fatal("service check failed")
	}
	for _, state := range []svc.State{svc.Running, svc.Running, svc.StopPending} {
		status := <-changes
		if status.State != state || state == svc.Running && status.Accepts&svc.AcceptStop == 0 {
			t.Fatal("unexpected service check state", status)
		}
	}
}
