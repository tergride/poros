package engine

import (
	"cmp"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/sagernet/bbolt"

	"PorosCore/internal/jsonrpc"
)

const (
	// HistoryFile keeps the traffic by the hour, apart from the data: it only grows with use and may be lost.
	HistoryFile  = "traffic.db"
	historyKeep  = 90 * 24 * time.Hour
	historyFlush = time.Minute
)

var bucketHours = []byte("hours")

// The lock covers collection, retries and reads. Closing a profile ends all access to its history.
type trafficHistory struct {
	mu      sync.Mutex
	db      *bbolt.DB
	closed  bool
	pending map[string]hourTraffic
}

func (s *trafficHistory) open(dir string) (*bbolt.DB, error) {
	if s.closed {
		return nil, os.ErrClosed
	}
	if s.db != nil {
		return s.db, nil
	}
	db, err := bbolt.Open(filepath.Join(dir, HistoryFile), 0o600, &bbolt.Options{Timeout: time.Second})
	if err != nil {
		return nil, err
	}
	if err = db.Update(func(tx *bbolt.Tx) error {
		_, err := tx.CreateBucketIfNotExists(bucketHours)
		return err
	}); err != nil {
		db.Close()
		return nil, err
	}
	s.db = db
	return db, nil
}

func (e *Engine) closeHistory() error {
	s := &e.history
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	err := e.flushHistoryLocked(nil)
	s.closed = true
	s.pending = nil
	if s.db != nil {
		err = errors.Join(err, s.db.Close())
		s.db = nil
	}
	return err
}

// hourTraffic is one hour of the history: bytes up and down by profile and by program.
type hourTraffic struct {
	Profiles map[string][2]int64 `json:"p,omitempty"`
	Apps     map[string][2]int64 `json:"a,omitempty"`
}

func mergeCounts(total, delta map[string][2]int64) map[string][2]int64 {
	if total == nil {
		return delta
	}
	for key, bytes := range delta {
		sum := total[key]
		total[key] = [2]int64{sum[0] + bytes[0], sum[1] + bytes[1]}
	}
	return total
}

func (h *hourTraffic) add(delta hourTraffic) {
	h.Profiles = mergeCounts(h.Profiles, delta.Profiles)
	h.Apps = mergeCounts(h.Apps, delta.Apps)
}

func hourKey(t time.Time) []byte {
	return binary.BigEndian.AppendUint64(nil, uint64(t.Unix()/3600))
}

func (e *Engine) recordHistory(h *historyTracker) {
	e.history.mu.Lock()
	err := e.flushHistoryLocked(h)
	e.history.mu.Unlock()
	if err != nil {
		log.Printf("traffic history: %v", err)
	}
}

// A failed write can outlive the connection. Keep its counts in the original hour until the transaction commits.
func (e *Engine) flushHistoryLocked(h *historyTracker) error {
	s := &e.history
	if s.closed {
		return os.ErrClosed
	}
	counted := h.take()
	hasCounts := len(counted.Profiles) != 0 || len(counted.Apps) != 0
	if !hasCounts && len(s.pending) == 0 {
		return nil
	}
	now := e.now()
	if hasCounts {
		if s.pending == nil {
			s.pending = make(map[string]hourTraffic)
		}
		key := string(hourKey(now))
		hour := s.pending[key]
		hour.add(counted)
		s.pending[key] = hour
	}
	return s.persist(e.dataDir, string(hourKey(now.Add(-historyKeep))))
}

func (s *trafficHistory) persist(dir, cutoff string) error {
	for key := range s.pending {
		if key < cutoff {
			delete(s.pending, key)
		}
	}
	db, err := s.open(dir)
	if err != nil {
		return err
	}
	err = db.Update(func(tx *bbolt.Tx) error {
		bucket := tx.Bucket(bucketHours)
		for key, counts := range s.pending {
			var hour hourTraffic
			if data := bucket.Get([]byte(key)); data != nil {
				_ = json.Unmarshal(data, &hour)
			}
			hour.add(counts)
			data, err := json.Marshal(hour)
			if err != nil {
				return err
			}
			if err := bucket.Put([]byte(key), data); err != nil {
				return err
			}
		}
		cursor := bucket.Cursor()
		// Deleting shifts the next entry into the current slot.
		for k, _ := cursor.First(); k != nil && string(k) < cutoff; k, _ = cursor.First() {
			if err := cursor.Delete(); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		clear(s.pending)
	}
	return err
}

// keepHistory records the history of a connection every historyFlush until ctx ends; the stop records the rest.
func (e *Engine) keepHistory(ctx context.Context, h *historyTracker) {
	ticker := time.NewTicker(historyFlush)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			e.recordHistory(h)
		}
	}
}

// TrafficHistory sums the history of the last q.Hours hours by profile and by program, the most first.
func (e *Engine) TrafficHistory(q TrafficQuery) (TrafficHistory, error) {
	if q.Hours < 1 || q.Hours > int(historyKeep/time.Hour) {
		return TrafficHistory{}, jsonrpc.Failed(ReasonInvalidValue, "hours must be from 1 to %d, not %d", int(historyKeep/time.Hour), q.Hours)
	}
	total, err := e.historyTotals(q.Hours)
	if err != nil {
		return TrafficHistory{}, err
	}
	return TrafficHistory{Profiles: trafficItems(total.Profiles), Apps: trafficItems(total.Apps)}, nil
}

func (e *Engine) historyTotals(hours int) (hourTraffic, error) {
	e.history.mu.Lock()
	defer e.history.mu.Unlock()
	if err := e.flushHistoryLocked(e.conn.history.Load()); err != nil {
		return hourTraffic{}, err
	}
	db, err := e.history.open(e.dataDir)
	if err != nil {
		return hourTraffic{}, err
	}
	var total hourTraffic
	from := hourKey(e.now().Add(-time.Duration(hours-1) * time.Hour))
	err = db.View(func(tx *bbolt.Tx) error {
		cursor := tx.Bucket(bucketHours).Cursor()
		for k, v := cursor.Seek(from); k != nil; k, v = cursor.Next() {
			var hour hourTraffic
			if json.Unmarshal(v, &hour) != nil {
				continue
			}
			total.add(hour)
		}
		return nil
	})
	return total, err
}

func trafficItems(sums map[string][2]int64) []TrafficItem {
	items := make([]TrafficItem, 0, len(sums))
	for key, bytes := range sums {
		items = append(items, TrafficItem{Key: key, Upload: bytes[0], Download: bytes[1]})
	}
	slices.SortFunc(items, func(a, b TrafficItem) int {
		return cmp.Or(cmp.Compare(b.Upload+b.Download, a.Upload+a.Download), strings.Compare(a.Key, b.Key))
	})
	return items
}

// historyOn tells whether a connection with these settings keeps the history; it needs the statistics.
func historyOn(s Settings) bool {
	return s.Stats && s.TrafficHistory
}
