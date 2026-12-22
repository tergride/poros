//go:build darwin && !cgo && !ios

package network

import "errors"

func addDNS(string, *rollback) error { return errors.New("SystemConfiguration is unavailable") }
