package engine

import (
	"reflect"
	"testing"
)

func TestReplaceRunningCancelsNetworkCheck(t *testing.T) {
	e, events := openTest(t, tempDir(t))
	empty := NetworkState{DNS: []DNSServer{}}
	e.conn.lifecycle.Lock()
	defer func() {
		// Keep the worker away from outside services even if an assertion fails.
		e.clearNetworkCheck()
		e.conn.running = nil
		*events = nil
		e.conn.lifecycle.Unlock()
		e.net.running.Wait()
		if len(*events) != 0 || !reflect.DeepEqual(e.NetworkState(), empty) {
			t.Error("the old check published a late result")
		}
	}()
	e.conn.running = &runningConnection{}
	e.net.state.Proxy.IP = "192.0.2.1"
	if state, err := e.CheckNetwork(); err != nil || !state.Checking {
		t.Fatalf("check did not start: %v", err)
	}
	e.net.mu.Lock()
	serial, cancel := e.net.serial, e.net.cancel
	defer cancel()
	canceled := false
	e.net.cancel = func() {
		canceled = true
		cancel()
	}
	e.net.mu.Unlock()
	*events = nil

	next := &runningConnection{}
	e.replaceRunning(next)
	if e.conn.running != next || !canceled || e.net.serial == serial {
		t.Fatal("the previous session's check was not canceled and invalidated")
	}
	if !reflect.DeepEqual(e.NetworkState(), empty) || !reflect.DeepEqual(*events, []event{{EventNetworkChanged, empty}}) {
		t.Fatal("the new session retained the previous IP or check status")
	}
}

func TestDisconnectClearsNetworkResultsOnlyOnce(t *testing.T) {
	var events []event
	e := &Engine{notify: func(method string, params any) {
		events = append(events, event{method, params})
	}}
	e.conn.lifecycle.Lock()
	defer e.conn.lifecycle.Unlock()
	e.conn.running = &runningConnection{}
	e.net.state = NetworkState{
		Direct: IPInfo{IP: "192.0.2.1"}, Proxy: IPInfo{IP: "198.51.100.1"},
		DNS: []DNSServer{{IP: "192.0.2.53"}}, Leak: LeakFound, CheckedAt: 1,
	}
	e.replaceRunning(nil)
	empty := NetworkState{DNS: []DNSServer{}}
	if e.conn.running != nil || !reflect.DeepEqual(e.NetworkState(), empty) || !reflect.DeepEqual(events, []event{{EventNetworkChanged, empty}}) {
		t.Fatal("disconnect did not clear and announce the old network results")
	}
	e.replaceRunning(&runningConnection{})
	e.replaceRunning(nil)
	if len(events) != 1 {
		t.Fatalf("replacing an empty network state sent extra events: %+v", events)
	}
}
