// Package watch implements the server-streaming assignment-watch
// endpoint shared by the Assigner and Slicelets.
//
// On the wire: GET /v1/dicer/{target}/watch?since=<gen> returns a
// long-lived chunked response that emits one [wire.WatchEvent] JSON
// object per line. Coalescing is performed in the [store.Subscription]:
// only the latest assignment is sent when the consumer falls behind.
package watch

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/nilbot/dicer-go/internal/store"
	"github.com/nilbot/dicer-go/internal/wire"
	"github.com/nilbot/dicer-go/pkg/dicer"
)

// Source is the read side of an assignment cache that a watch endpoint
// can subscribe to. Implemented by [store.Memory] and the Slicelet's
// fan-out cache.
type Source interface {
	Watch(ctx context.Context, target dicer.Target) (*store.Subscription, error)
}

// PingPeriod is the maximum interval the server will go without
// sending some kind of event to the client. When no assignment update
// has occurred within the period, a heartbeat event is emitted so the
// client can detect a stalled connection.
var PingPeriod = 30 * time.Second

// Handler returns an http.Handler that serves the watch endpoint
// rooted at /v1/dicer/. The target is the second path segment.
func Handler(src Source) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		target, ok := parseTarget(r.URL.Path, "/watch")
		if !ok {
			http.Error(w, "watch: malformed path", http.StatusBadRequest)
			return
		}
		tgt, err := dicer.NewTarget(target)
		if err != nil {
			http.Error(w, "watch: invalid target: "+err.Error(), http.StatusBadRequest)
			return
		}
		since, _ := parseSince(r.URL.Query().Get("since"))
		serveWatch(w, r, src, tgt, since)
	})
}

func serveWatch(w http.ResponseWriter, r *http.Request, src Source, target dicer.Target, since dicer.Generation) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "watch: streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)

	ctx := r.Context()
	sub, err := src.Watch(ctx, target)
	if err != nil {
		// Status was already written; surface the error in a final line.
		_ = writeEvent(w, flusher, wire.WatchEvent{Heartbeat: true})
		return
	}
	defer sub.Cancel()

	enc := json.NewEncoder(w)
	tick := time.NewTicker(PingPeriod)
	defer tick.Stop()
	for {
		select {
		case a, ok := <-sub.Updates:
			if !ok {
				return
			}
			if a == nil {
				continue
			}
			if !since.IsEmpty() && !a.Generation.After(since) {
				// Client is already at least at this generation.
				continue
			}
			since = a.Generation
			ev := wire.WatchEvent{Assignment: ptrAssignment(wire.EncodeAssignment(a))}
			if err := enc.Encode(ev); err != nil {
				return
			}
			flusher.Flush()
		case <-tick.C:
			if err := enc.Encode(wire.WatchEvent{Heartbeat: true}); err != nil {
				return
			}
			flusher.Flush()
		case <-ctx.Done():
			return
		}
	}
}

func writeEvent(w http.ResponseWriter, flusher http.Flusher, ev wire.WatchEvent) error {
	enc := json.NewEncoder(w)
	if err := enc.Encode(ev); err != nil {
		return err
	}
	flusher.Flush()
	return nil
}

func ptrAssignment(m wire.AssignmentMsg) *wire.AssignmentMsg { return &m }

// parseTarget extracts the target name from a path of the form
// "/v1/dicer/{target}{tail}".
func parseTarget(path, tail string) (string, bool) {
	const prefix = "/v1/dicer/"
	if !strings.HasPrefix(path, prefix) {
		return "", false
	}
	rest := path[len(prefix):]
	if !strings.HasSuffix(rest, tail) {
		return "", false
	}
	return rest[:len(rest)-len(tail)], true
}

func parseSince(s string) (dicer.Generation, error) {
	if s == "" {
		return dicer.EmptyGeneration, nil
	}
	// Format: "<incarnation>#<number>"
	parts := strings.SplitN(s, "#", 2)
	if len(parts) != 2 {
		return dicer.EmptyGeneration, fmt.Errorf("watch: bad since=%q", s)
	}
	inc, err := strconv.ParseUint(parts[0], 10, 64)
	if err != nil {
		return dicer.EmptyGeneration, err
	}
	num, err := strconv.ParseUint(parts[1], 10, 64)
	if err != nil {
		return dicer.EmptyGeneration, err
	}
	return dicer.Generation{Incarnation: dicer.Incarnation(inc), Number: num}, nil
}
