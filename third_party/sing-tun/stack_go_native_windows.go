//go:build !amd64 || (!with_wintun_shared && !poros_tun_service)

package tun

type goWindowsDevice = *NativeTun
