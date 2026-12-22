//go:build !linux || android

package engine

func tunRequirements() []string { return nil }
