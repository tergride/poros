//go:build !windows || !amd64 || !poros_tun_service

package engine

import "context"

const serviceTun = false

func checkServiceTunnel(context.Context, Settings) error { return nil }
