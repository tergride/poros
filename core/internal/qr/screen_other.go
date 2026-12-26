//go:build !windows

package qr

import "image"

const ScreenSupported = false

func Screen() (*image.Gray, error) {
	return nil, ErrUnsupported
}
