// Package mobile manages the process-wide engine shared by Android clients.
package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync"

	"PorosCore/engine"
	"PorosCore/internal/secrets"
)

type Host struct {
	mu      sync.Mutex
	core    *engine.Engine
	dir     string
	preview *engine.MobilePreview
}

// The keyring must not outlive the JNI frame that opens the database.
func (h *Host) Info(dir string, keys secrets.Keyring) ([]byte, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if keys == nil || !filepath.IsAbs(dir) || (h.core != nil && dir != h.dir) {
		return nil, errors.New("invalid mobile profile")
	}
	if h.core == nil {
		core, err := engine.OpenMobile(engine.Config{DataDir: dir, Keyring: keys})
		if err != nil {
			return nil, err
		}
		h.core, h.dir = core, dir
	}
	info, err := h.core.Handlers()[engine.MethodAppInfo](context.Background(), nil)
	if err != nil {
		return nil, err
	}
	return json.Marshal(info)
}

func (h *Host) Close() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.core == nil {
		return nil
	}
	err := h.core.Close()
	h.core, h.dir = nil, ""
	h.preview = nil
	return err
}
