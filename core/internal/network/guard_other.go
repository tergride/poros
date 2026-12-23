//go:build (!linux && !darwin) || android || ios

package network

import "errors"

func ServeGuard() error { return errors.New("system guard unavailable") }

func ProtectPath() string { return "" }
