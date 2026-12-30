//go:build ((!linux && !darwin) || android || ios) && !(windows && amd64 && poros_tun_service)

package network

import (
	"context"
	"errors"
)

func Status() string                       { return "" }
func Manage(context.Context, string) error { return errors.New("network helper unavailable") }
