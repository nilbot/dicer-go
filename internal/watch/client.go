package watch

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/nilbot/dicer-go/internal/wire"
	"github.com/nilbot/dicer-go/pkg/dicer"
)

// Client streams assignment updates from a remote watch endpoint.
//
// Reconnection is handled transparently: when the underlying stream
// drops (transient network error, server restart, etc.), the client
// backs off and reopens, resuming from the last seen generation.
//
// The Updates channel is closed when Stop is called or when ctx is
// cancelled.
type Client struct {
	httpc      *http.Client
	baseURL    string // e.g. http://localhost:24510
	target     dicer.Target
	backoff    backoff
	OnError    func(err error) // optional callback for logging
	StopHook   func()          // optional callback fired right before Stop returns
	updates    chan *dicer.Assignment
	stopOnce   chan struct{}
	since      dicer.Generation
	stopCalled bool
}

// New creates a Client. baseURL must include the scheme and host
// (e.g. "http://dicer-assigner:24500"). Call [Client.Run] from a
// dedicated goroutine.
func New(httpc *http.Client, baseURL string, target dicer.Target) *Client {
	if httpc == nil {
		httpc = &http.Client{Timeout: 0}
	}
	return &Client{
		httpc:    httpc,
		baseURL:  baseURL,
		target:   target,
		backoff:  backoff{Initial: 100 * time.Millisecond, Max: 5 * time.Second, Factor: 2},
		updates:  make(chan *dicer.Assignment, 1),
		stopOnce: make(chan struct{}),
	}
}

// Updates returns the channel that emits the latest known assignment.
// Coalesced: only the most-recent generation is preserved when the
// consumer falls behind.
func (c *Client) Updates() <-chan *dicer.Assignment { return c.updates }

// Stop terminates the watch loop. Idempotent; may be called from any
// goroutine.
func (c *Client) Stop() {
	if c.stopCalled {
		return
	}
	c.stopCalled = true
	close(c.stopOnce)
	if c.StopHook != nil {
		c.StopHook()
	}
}

// Run drives the watch loop until ctx is done or [Client.Stop] is
// called. Errors are reported via OnError; the loop reconnects with
// exponential backoff after every error.
func (c *Client) Run(ctx context.Context) {
	defer close(c.updates)
	for {
		select {
		case <-ctx.Done():
			return
		case <-c.stopOnce:
			return
		default:
		}
		if err := c.runOnce(ctx); err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return
			}
			if c.OnError != nil {
				c.OnError(err)
			}
			select {
			case <-time.After(c.backoff.Next()):
			case <-ctx.Done():
				return
			case <-c.stopOnce:
				return
			}
			continue
		}
		c.backoff.Reset()
	}
}

func (c *Client) runOnce(ctx context.Context) error {
	u, err := url.Parse(c.baseURL)
	if err != nil {
		return fmt.Errorf("watch: parse base URL: %w", err)
	}
	u.Path = fmt.Sprintf("/v1/dicer/%s/watch", c.target.Name)
	if !c.since.IsEmpty() {
		q := u.Query()
		q.Set("since", c.since.String())
		u.RawQuery = q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	resp, err := c.httpc.Do(req)
	if err != nil {
		return fmt.Errorf("watch: dial: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("watch: unexpected status %d", resp.StatusCode)
	}
	dec := json.NewDecoder(bufio.NewReader(resp.Body))
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-c.stopOnce:
			return nil
		default:
		}
		var ev wire.WatchEvent
		if err := dec.Decode(&ev); err != nil {
			if errors.Is(err, io.EOF) {
				return fmt.Errorf("watch: stream closed by server")
			}
			return fmt.Errorf("watch: decode: %w", err)
		}
		if ev.Heartbeat {
			continue
		}
		if ev.Assignment == nil {
			continue
		}
		a, err := wire.DecodeAssignment(*ev.Assignment)
		if err != nil {
			return fmt.Errorf("watch: decode assignment: %w", err)
		}
		c.since = a.Generation
		select {
		case c.updates <- a:
		default:
			// Drain stale, re-publish latest.
			select {
			case <-c.updates:
			default:
			}
			c.updates <- a
		}
	}
}

// backoff is the classic exponential-with-cap used by Run.
type backoff struct {
	Initial, Max time.Duration
	Factor       int
	current      time.Duration
}

func (b *backoff) Next() time.Duration {
	if b.current == 0 {
		b.current = b.Initial
	} else {
		b.current *= time.Duration(b.Factor)
		if b.current > b.Max {
			b.current = b.Max
		}
	}
	return b.current
}

func (b *backoff) Reset() { b.current = 0 }
