package engine

func (t ConnectionTarget) matches(s Settings) bool {
	return t.Server == s.Server && t.Preset == s.Preset && t.Tun == s.Tun
}

// A selection is saved separately so it survives a declined prompt. The previous start can reach
// idle while that save cancels a login. Only its request ID, not its transient state, can authorize
// the continuation. A Stop advances the ID even if the core is already idle.
func (e *Engine) requestConnection(req ConnectionStart) (ConnectionState, error) {
	target := req.Target
	if target == nil {
		return e.StartConnection()
	}
	e.writeMu.Lock()
	defer e.writeMu.Unlock()
	settings, err := e.Settings()
	if err != nil {
		return ConnectionState{}, err
	}
	e.conn.mu.Lock()
	defer e.conn.mu.Unlock()
	state := e.conn.state
	if target.RequestID != e.conn.serial || e.conn.cancelStart == nil || !target.matches(settings) {
		return state, nil
	}
	switch state.State {
	case ConnectionRunning:
		if state.ServerID == target.Server && state.Preset == target.Preset && state.Tun == target.Tun {
			return state, nil
		}
	case ConnectionStarting:
		if a := e.conn.applied; a != nil && !a.intentChanged && target.matches(a.settings) {
			return state, nil
		}
	}
	return e.startConnectionLocked()
}
