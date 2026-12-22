//go:build (!linux && !darwin) || android || ios

package network

import (
	"context"
	"errors"
)

func Status() string                       { return "" }
func Manage(context.Context, string) error { return errors.New("network helper unavailable") }
