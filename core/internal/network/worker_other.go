//go:build !(windows && amd64 && poros_tun_service)

package network

func WorkerRole() string { return "" }

func PinWorker(bool) (func(), error) { return nil, nil }
