package engine

import "sync"

// bucketTraffic holds the bytes that went through each server, by its ID.
var bucketTraffic = []byte("traffic")

// trafficTotal is what went through one server: upload and download in bytes.
type trafficTotal struct {
	Upload   int64 `json:"upload"`
	Download int64 `json:"download"`
}

// serverTraffic counts the bytes of each server in memory and keeps them in bucketTraffic now and then.
type serverTraffic struct {
	mu     sync.Mutex
	flush  sync.Mutex
	totals map[string]trafficTotal
	dirty  map[string]bool
	active *trafficCounter
}

func (e *Engine) loadTraffic() error {
	e.traffic.totals, e.traffic.dirty = map[string]trafficTotal{}, map[string]bool{}
	return e.db.View(func(tx *profileTx) error {
		for key := range tx.keys(bucketTraffic) {
			var total trafficTotal
			if _, err := getJSON(tx, bucketTraffic, key, &total); err != nil {
				return err
			}
			e.traffic.totals[string(key)] = total
		}
		return nil
	})
}

// addTraffic counts bytes that went through a server; saveTraffic keeps them.
func (e *Engine) addTraffic(id string, upload, download int64) {
	e.traffic.mu.Lock()
	defer e.traffic.mu.Unlock()
	e.traffic.add(id, upload, download)
}

func (s *serverTraffic) add(id string, upload, download int64) {
	if upload <= 0 && download <= 0 {
		return
	}
	total := s.totals[id]
	total.Upload += max(upload, 0)
	total.Download += max(download, 0)
	s.totals[id] = total
	s.dirty[id] = true
}

func (e *Engine) trafficOf(id string) trafficTotal {
	e.traffic.mu.Lock()
	defer e.traffic.mu.Unlock()
	return e.traffic.totals[id]
}

// saveTraffic writes the totals that changed since the last save.
func (e *Engine) saveTraffic() error {
	s := &e.traffic
	s.flush.Lock()
	defer s.flush.Unlock()

	s.mu.Lock()
	changed := make(map[string]trafficTotal, len(s.dirty))
	for id := range s.dirty {
		changed[id] = s.totals[id]
	}
	clear(s.dirty)
	s.mu.Unlock()
	if len(changed) == 0 {
		return nil
	}
	err := e.db.Update(func(tx *profileTx) error {
		for id, total := range changed {
			if err := putJSON(tx, bucketTraffic, []byte(id), total); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		s.mu.Lock()
		for id := range changed {
			s.dirty[id] = true
		}
		s.mu.Unlock()
	}
	return err
}

// ResetTraffic sets the traffic of servers back to nothing.
func (e *Engine) ResetTraffic(query ServersQuery) error {
	e.writeMu.Lock()
	defer e.writeMu.Unlock()
	groups, err := e.queryGroups(query)
	if err != nil || len(groups) == 0 {
		return err
	}
	if err := e.traffic.reset(e.db, groups); err != nil {
		return err
	}
	for groupID := range groups {
		e.notify(EventServersChanged, ServersChanged{GroupID: groupID})
	}
	return nil
}

func (s *serverTraffic) reset(db *profileDB, groups map[string][]string) error {
	// Keep an older snapshot from reaching disk after the reset.
	s.flush.Lock()
	defer s.flush.Unlock()
	if err := db.Update(func(tx *profileTx) error {
		for _, ids := range groups {
			for _, id := range ids {
				if err := tx.remove(bucketTraffic, []byte(id)); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		return err
	}

	// Count new bytes from the successful reset, including on an active connection.
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, ids := range groups {
		for _, id := range ids {
			if c := s.active; c != nil && c.serverID == id {
				c.saved = c.total()
			}
			delete(s.totals, id)
			delete(s.dirty, id)
		}
	}
	return nil
}

// serverView is a server with what Poros measured of it: delay, traffic, speed and IP.
func (e *Engine) serverView(r serverRecord, groupID string) Server {
	view := r.view(groupID)
	view.Latency = e.latencyOf(r.ID)
	traffic := e.trafficOf(r.ID)
	view.Upload, view.Download = traffic.Upload, traffic.Download
	speed := e.results.speedOf(r.ID)
	view.SpeedDown, view.SpeedUp = speed.Download, speed.Upload
	ip := e.results.ipOf(r.ID)
	view.ExitIP, view.ExitCountry = ip.IP, ip.Country
	return view
}
