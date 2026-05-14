package wire

import (
	"encoding/json"
	"fmt"

	"github.com/nilbot/dicer-go/pkg/dicer"
)

// WatchEvent is one server-streamed update on the Watch endpoint.
// Either Assignment or Heartbeat is set; the encoder writes
// {"assignment": {...}} or {"heartbeat": true} per line.
type WatchEvent struct {
	Assignment *AssignmentMsg `json:"assignment,omitempty"`
	Heartbeat  bool           `json:"heartbeat,omitempty"`
}

// HeartbeatRequest is the Slicelet's periodic ping to the Assigner so
// the Assigner can track healthy resources. Mirrors the upstream
// HealthWatcher input.
type HeartbeatRequest struct {
	Squid       SquidMsg `json:"squid"`
	Healthy     bool     `json:"healthy"`
	GenerationN uint64   `json:"generation_number,omitempty"`
	Incarnation uint64   `json:"incarnation,omitempty"`
}

// HeartbeatResponse is empty success; non-2xx is failure.
type HeartbeatResponse struct {
	// LatestGeneration tells the Slicelet what the Assigner currently
	// holds, so a stale Slicelet can decide to reconnect or refetch.
	LatestGeneration GenerationMsg `json:"latest_generation"`
}

// LoadReport is one batch of per-slice load measurements.
type LoadReport struct {
	Squid    SquidMsg     `json:"squid"`
	Measures []LoadSample `json:"measures"`
}

// LoadSample is one slice's accumulated load over a flush window.
type LoadSample struct {
	Low  string  `json:"low"`            // hex-encoded SliceKey.RawBytes
	High string  `json:"high,omitempty"` // hex-encoded; empty means Inf
	Load float64 `json:"load"`
}

// AssignmentMsg is the wire form of [dicer.Assignment].
type AssignmentMsg struct {
	Generation      GenerationMsg        `json:"generation"`
	ConsistencyMode string               `json:"consistency_mode"`
	Frozen          bool                 `json:"frozen,omitempty"`
	Entries         []SliceAssignmentMsg `json:"entries"`
}

// SliceAssignmentMsg is one entry in [AssignmentMsg].
type SliceAssignmentMsg struct {
	Low             string        `json:"low"`
	High            string        `json:"high,omitempty"`
	Resources       []SquidMsg    `json:"resources"`
	Generation      GenerationMsg `json:"generation"`
	PrimaryRateLoad float64       `json:"primary_rate_load,omitempty"`
}

// GenerationMsg is the wire form of [dicer.Generation].
type GenerationMsg struct {
	Incarnation uint64 `json:"incarnation"`
	Number      uint64 `json:"number"`
}

// SquidMsg is the wire form of [dicer.Squid].
type SquidMsg struct {
	Address string `json:"address"`
	UID     string `json:"uid,omitempty"`
}

// EncodeAssignment renders a in wire form.
func EncodeAssignment(a *dicer.Assignment) AssignmentMsg {
	out := AssignmentMsg{
		Generation:      EncodeGeneration(a.Generation),
		ConsistencyMode: a.ConsistencyMode.String(),
		Frozen:          a.Frozen,
		Entries:         make([]SliceAssignmentMsg, 0, len(a.Entries())),
	}
	for _, e := range a.Entries() {
		entry := SliceAssignmentMsg{
			Low:             hex(e.Slice.LowInclusive.RawBytes()),
			Resources:       encodeSquids(e.Resources),
			Generation:      EncodeGeneration(e.Generation),
			PrimaryRateLoad: e.PrimaryRateLoad,
		}
		if e.Slice.HighExclusive.IsFinite() {
			entry.High = hex(e.Slice.HighExclusive.AsFinite().RawBytes())
		}
		out.Entries = append(out.Entries, entry)
	}
	return out
}

// DecodeAssignment is the inverse of [EncodeAssignment].
func DecodeAssignment(m AssignmentMsg) (*dicer.Assignment, error) {
	gen := DecodeGeneration(m.Generation)
	mode := dicer.Affinity
	if m.ConsistencyMode == "Strong" {
		mode = dicer.Strong
	}
	entries := make([]dicer.SliceAssignment, 0, len(m.Entries))
	for _, e := range m.Entries {
		low := decodeKey(e.Low)
		var high dicer.HighSliceKey = dicer.Inf
		if e.High != "" {
			high = decodeKey(e.High)
		}
		s, err := dicer.NewSlice(low, high)
		if err != nil {
			return nil, fmt.Errorf("wire: %w", err)
		}
		resources := make([]dicer.Squid, 0, len(e.Resources))
		for _, r := range e.Resources {
			addr, err := dicer.NewResourceAddress(r.Address)
			if err != nil {
				return nil, fmt.Errorf("wire: %w", err)
			}
			resources = append(resources, dicer.NewSquid(addr, r.UID))
		}
		entries = append(entries, dicer.SliceAssignment{
			Slice:           s,
			Resources:       resources,
			Generation:      DecodeGeneration(e.Generation),
			PrimaryRateLoad: e.PrimaryRateLoad,
		})
	}
	return dicer.NewAssignment(gen, mode, m.Frozen, entries)
}

// EncodeGeneration is a trivial accessor for symmetry.
func EncodeGeneration(g dicer.Generation) GenerationMsg {
	return GenerationMsg{Incarnation: uint64(g.Incarnation), Number: g.Number}
}

// DecodeGeneration is the inverse.
func DecodeGeneration(g GenerationMsg) dicer.Generation {
	return dicer.Generation{Incarnation: dicer.Incarnation(g.Incarnation), Number: g.Number}
}

// EncodeSquid renders s in wire form.
func EncodeSquid(s dicer.Squid) SquidMsg {
	return SquidMsg{Address: s.Address.URI, UID: s.UID}
}

// DecodeSquid is the inverse.
func DecodeSquid(m SquidMsg) (dicer.Squid, error) {
	addr, err := dicer.NewResourceAddress(m.Address)
	if err != nil {
		return dicer.Squid{}, err
	}
	return dicer.NewSquid(addr, m.UID), nil
}

func encodeSquids(rs []dicer.Squid) []SquidMsg {
	out := make([]SquidMsg, 0, len(rs))
	for _, r := range rs {
		out = append(out, EncodeSquid(r))
	}
	return out
}

func hex(b []byte) string {
	const hextable = "0123456789abcdef"
	if len(b) == 0 {
		return ""
	}
	out := make([]byte, len(b)*2)
	for i, v := range b {
		out[i*2] = hextable[v>>4]
		out[i*2+1] = hextable[v&0x0f]
	}
	return string(out)
}

func decodeKey(s string) dicer.SliceKey {
	if s == "" {
		return dicer.Empty
	}
	b := make([]byte, len(s)/2)
	for i := 0; i < len(b); i++ {
		hi := hexDigit(s[2*i])
		lo := hexDigit(s[2*i+1])
		b[i] = (hi << 4) | lo
	}
	return dicer.SliceKeyOf(b)
}

func hexDigit(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10
	}
	return 0
}

// MarshalJSON / UnmarshalJSON are unused but kept here to make the
// json package import-load deterministic regardless of build tags.
var _ = json.Marshal
