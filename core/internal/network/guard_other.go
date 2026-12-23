//go:build !linux || android

package network

import "errors"

func ServeGuard() error { return errors.New("system guard unavailable") }

func ProtectPath() string { return "" }
