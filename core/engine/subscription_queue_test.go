package engine

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/sagernet/bbolt"
)

func TestSubscriptionAdditionRequiresReadableCatalog(t *testing.T) {
	e, events := openTest(t, tempDir(t))
	if err := e.db.Update(func(tx *bbolt.Tx) error {
		return tx.Bucket(bucketGroups).Put([]byte("broken"), []byte("{"))
	}); err != nil {
		t.Fatal(err)
	}
	requested := false
	e.client.Transport = auditTransport(func(r *http.Request) (*http.Response, error) {
		requested = true
		return nil, errors.New("unexpected download")
	})
	if _, err := e.AddSubscription(t.Context(), AddSubscription{URL: "https://provider.invalid/sub"}); err == nil || requested || len(*events) != 0 {
		t.Fatal("attempted to add a subscription without checking the existing groups")
	}
}

type queuedUpdateContext struct {
	context.Context
	waiting chan struct{}
	once    sync.Once
}

func (c *queuedUpdateContext) Done() <-chan struct{} {
	c.once.Do(func() { close(c.waiting) })
	return c.Context.Done()
}

func waitSubscriptionStep[T any](t *testing.T, step string, ch <-chan T) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", step)
		var zero T
		return zero
	}
}

func TestSubscriptionUpdateQueue(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	body := []byte(vless("edge.example", "Edge"))
	feeds := feedTransport{"/first": body, "/second": body}
	e.client.Transport = feeds
	add := func(path string) string {
		t.Helper()
		u, err := e.AddSubscription(t.Context(), AddSubscription{URL: "https://provider.invalid" + path})
		if err != nil {
			t.Fatal(err)
		}
		return u.Group.ID
	}
	first, second := add("/first"), add("/second")
	requests, release := make(chan string, 3), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	e.client.Transport = auditTransport(func(r *http.Request) (*http.Response, error) {
		requests <- r.URL.Path
		if r.URL.Path == "/first" {
			<-release
		}
		return feeds.RoundTrip(r)
	})
	update := func(ctx context.Context, id string) <-chan error {
		done := make(chan error, 1)
		go func() {
			_, err := e.UpdateSubscription(ctx, id)
			done <- err
		}()
		return done
	}
	active := update(t.Context(), first)
	if got := waitSubscriptionStep(t, "the first download", requests); got != "/first" {
		t.Fatalf("unexpected first request: %s", got)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	queued := &queuedUpdateContext{Context: ctx, waiting: make(chan struct{})}
	pending := update(queued, first)
	waitSubscriptionStep(t, "the second update to queue", queued.waiting)
	other := update(t.Context(), second)
	if err := waitSubscriptionStep(t, "the other subscription", other); err != nil {
		t.Fatal(err)
	}
	if got := waitSubscriptionStep(t, "the other download", requests); got != "/second" {
		t.Fatalf("unexpected request while the first download was pending: %s", got)
	}
	cancel()
	if err := waitSubscriptionStep(t, "the canceled update", pending); !errors.Is(err, context.Canceled) {
		t.Fatalf("queued update: %v, want context.Canceled", err)
	}
	unblock()
	if err := waitSubscriptionStep(t, "the first update", active); err != nil {
		t.Fatal(err)
	}
	if len(requests) != 0 {
		t.Error("the canceled update reached the provider")
	}
	e.updatingMu.Lock()
	defer e.updatingMu.Unlock()
	if n := len(e.updating); n != 0 {
		t.Errorf("%d subscription queues left after the updates", n)
	}
}
