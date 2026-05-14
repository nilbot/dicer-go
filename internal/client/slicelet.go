package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nilbot/dicer-go/internal/metrics"
	"github.com/nilbot/dicer-go/internal/store"
	"github.com/nilbot/dicer-go/internal/watch"
	"github.com/nilbot/dicer-go/internal/wire"
	"github.com/nilbot/dicer-go/pkg/dicer"
)

// Slicelet is the concrete implementation of [dicer.Slicelet].
type Slicelet struct {
	cfg     dicer.SliceletConfig
	httpc   *http.Client
	logger  *slog.Logger
	metrics *metrics.Registry

	target dicer.Target
	squid  dicer.Squid

	current atomic.Pointer[dicer.Assignment]

	// loadCh accepts per-key load increments from request handlers
	// without blocking. The flush goroutine drains it.
	loadCh chan loadIncrement

	// Local cache state for the Watch fan-out to Clerks.
	cache *store.Memory

	server *http.Server

	stopOnce sync.Once
	stop     chan struct{}
	wg       sync.WaitGroup

	listenerMu sync.Mutex
	listener   dicer.SliceletListener
}

type loadIncrement struct {
	key dicer.SliceKey
	v   float64
	gen dicer.Generation
}

// NewSlicelet constructs a Slicelet.
func NewSlicelet(cfg dicer.SliceletConfig, m *metrics.Registry, logger *slog.Logger) (*Slicelet, error) {
	if cfg.TargetName == "" {
		return nil, errors.New("client: SliceletConfig.TargetName required")
	}
	if cfg.AssignerHost == "" {
		return nil, errors.New("client: SliceletConfig.AssignerHost required")
	}
	if cfg.PodIP == "" {
		cfg.PodIP = os.Getenv("POD_IP")
	}
	if cfg.PodUID == "" {
		cfg.PodUID = os.Getenv("POD_UID")
	}
	if cfg.Namespace == "" {
		cfg.Namespace = os.Getenv("NAMESPACE")
	}
	if cfg.Location == "" {
		cfg.Location = os.Getenv("LOCATION")
	}
	if cfg.RPCPort == 0 {
		cfg.RPCPort = 24510
	}
	if cfg.WatchTimeout == 0 {
		cfg.WatchTimeout = 30 * time.Second
	}
	if cfg.LoadFlushPeriod == 0 {
		cfg.LoadFlushPeriod = time.Second
	}
	if cfg.LoadFlushBufSize == 0 {
		cfg.LoadFlushBufSize = 4096
	}
	if m == nil {
		m = metrics.NewRegistry(false)
	}
	if logger == nil {
		logger = slog.Default()
	}
	target, err := dicer.NewTarget(cfg.TargetName)
	if err != nil {
		return nil, err
	}
	addr, err := dicer.NewResourceAddress(fmt.Sprintf("dicer://%s:%d", cfg.PodIP, cfg.RPCPort))
	if err != nil {
		return nil, err
	}
	uid := cfg.PodUID
	if uid == "" {
		uid = fmt.Sprintf("uid-%d", time.Now().UnixNano())
	}
	return &Slicelet{
		cfg:     cfg,
		httpc:   &http.Client{Timeout: 0},
		logger:  logger,
		metrics: m,
		target:  target,
		squid:   dicer.NewSquid(addr, uid),
		loadCh:  make(chan loadIncrement, cfg.LoadFlushBufSize),
		cache:   store.NewMemory(),
		stop:    make(chan struct{}),
	}, nil
}

// Start implements [dicer.Slicelet].
func (s *Slicelet) Start(ctx context.Context, selfPort int, listener dicer.SliceletListener) error {
	if selfPort > 0 {
		s.cfg.RPCPort = selfPort
	}
	s.setListener(listener)

	// Begin serving the local Watch fan-out.
	mux := http.NewServeMux()
	mux.Handle("/v1/dicer/", watch.Handler(s.cache))
	s.server = &http.Server{
		Addr:              fmt.Sprintf(":%d", s.cfg.RPCPort),
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	listener2, err := listenerSocket(s.cfg.RPCPort)
	if err != nil {
		return err
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		if err := s.server.Serve(listener2); err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.logger.Error("slicelet RPC server exited", "err", err)
		}
	}()

	// Start watching the Assigner.
	s.wg.Add(2)
	go func() { defer s.wg.Done(); s.runWatch(ctx) }()
	go func() { defer s.wg.Done(); s.runHeartbeatAndFlush(ctx) }()
	return nil
}

// CreateHandle implements [dicer.Slicelet].
func (s *Slicelet) CreateHandle(k dicer.SliceKey) dicer.SliceKeyHandle {
	cur := s.current.Load()
	var startGen dicer.Generation
	if cur != nil {
		startGen = cur.Generation
	}
	return &sliceKeyHandle{
		owner: s,
		key:   k,
		start: startGen,
	}
}

// AssignedSlices implements [dicer.Slicelet]. Returns slices whose
// replica set contains s.squid in the current assignment.
func (s *Slicelet) AssignedSlices() []dicer.Slice {
	a := s.current.Load()
	if a == nil {
		return nil
	}
	out := make([]dicer.Slice, 0)
	for _, e := range a.Entries() {
		if e.HasResource(s.squid, a.ConsistencyMode) {
			out = append(out, e.Slice)
		}
	}
	return out
}

// Squid implements [dicer.Slicelet].
func (s *Slicelet) Squid() dicer.Squid { return s.squid }

// Stop implements [dicer.Slicelet].
func (s *Slicelet) Stop() error {
	s.stopOnce.Do(func() { close(s.stop) })
	if s.server != nil {
		shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.server.Shutdown(shutCtx)
	}
	s.wg.Wait()
	_ = s.cache.Close()
	return nil
}

func (s *Slicelet) setListener(l dicer.SliceletListener) {
	s.listenerMu.Lock()
	s.listener = l
	s.listenerMu.Unlock()
}

func (s *Slicelet) notifyListener(ctx context.Context, a *dicer.Assignment) {
	s.listenerMu.Lock()
	l := s.listener
	s.listenerMu.Unlock()
	if l != nil {
		l.OnAssignmentUpdated(ctx, a)
	}
}

func (s *Slicelet) runWatch(ctx context.Context) {
	host := ensureScheme(s.cfg.AssignerHost)
	w := watch.New(s.httpc, host, s.target)
	w.OnError = func(err error) {
		s.logger.Warn("slicelet watch error", "err", err)
	}
	go w.Run(ctx)
	for {
		select {
		case <-s.stop:
			w.Stop()
			return
		case a, ok := <-w.Updates():
			if !ok {
				return
			}
			s.current.Store(a)
			// Re-publish to local cache so Clerks watching this
			// Slicelet see the same assignment.
			_ = s.cache.Inform(ctx, s.target, a)
			s.notifyListener(ctx, a)
		}
	}
}

func (s *Slicelet) runHeartbeatAndFlush(ctx context.Context) {
	hbTick := time.NewTicker(5 * time.Second)
	flushTick := time.NewTicker(s.cfg.LoadFlushPeriod)
	defer hbTick.Stop()
	defer flushTick.Stop()
	loads := make(map[string]*aggSample) // keyed by slice low+high
	s.sendHeartbeat(ctx)
	for {
		select {
		case <-s.stop:
			s.flushLoads(ctx, loads)
			return
		case <-hbTick.C:
			s.sendHeartbeat(ctx)
		case <-flushTick.C:
			s.flushLoads(ctx, loads)
			loads = make(map[string]*aggSample)
		case inc := <-s.loadCh:
			s.aggregateInc(loads, inc)
		}
	}
}

type aggSample struct {
	low, high string
	load      float64
}

func (s *Slicelet) aggregateInc(loads map[string]*aggSample, inc loadIncrement) {
	// Look up which slice the key belongs to in the current assignment.
	a := s.current.Load()
	if a == nil {
		return
	}
	entry := a.LookUp(inc.key)
	low := hexBytes(entry.Slice.LowInclusive.RawBytes())
	high := ""
	if entry.Slice.HighExclusive.IsFinite() {
		high = hexBytes(entry.Slice.HighExclusive.AsFinite().RawBytes())
	}
	key := low + "|" + high
	if sample, ok := loads[key]; ok {
		sample.load += inc.v
	} else {
		loads[key] = &aggSample{low: low, high: high, load: inc.v}
	}
}

func (s *Slicelet) flushLoads(ctx context.Context, loads map[string]*aggSample) {
	if len(loads) == 0 {
		return
	}
	measures := make([]wire.LoadSample, 0, len(loads))
	for _, v := range loads {
		measures = append(measures, wire.LoadSample{Low: v.low, High: v.high, Load: v.load})
	}
	rep := wire.LoadReport{
		Squid:    wire.EncodeSquid(s.squid),
		Measures: measures,
	}
	body, _ := json.Marshal(rep)
	url := fmt.Sprintf("%s/v1/dicer/%s/load", ensureScheme(s.cfg.AssignerHost), s.target.Name)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.httpc.Do(req)
	if err != nil {
		s.logger.Warn("slicelet flushLoads", "err", err)
		return
	}
	_ = resp.Body.Close()
}

func (s *Slicelet) sendHeartbeat(ctx context.Context) {
	hb := wire.HeartbeatRequest{
		Squid:   wire.EncodeSquid(s.squid),
		Healthy: true,
	}
	body, _ := json.Marshal(hb)
	url := fmt.Sprintf("%s/v1/dicer/%s/heartbeat", ensureScheme(s.cfg.AssignerHost), s.target.Name)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.httpc.Do(req)
	if err != nil {
		s.logger.Debug("slicelet heartbeat", "err", err)
		return
	}
	_ = resp.Body.Close()
}

// sliceKeyHandle is the per-request token returned by CreateHandle.
type sliceKeyHandle struct {
	owner *Slicelet
	key   dicer.SliceKey
	start dicer.Generation
}

func (h *sliceKeyHandle) Key() dicer.SliceKey { return h.key }

func (h *sliceKeyHandle) IsAssignedContinuously() bool {
	cur := h.owner.current.Load()
	if cur == nil {
		return false
	}
	entry := cur.LookUp(h.key)
	if !entry.HasResource(h.owner.squid, cur.ConsistencyMode) {
		return false
	}
	// The entry's recorded Generation tells us when the assignment of
	// the slice last changed. If that generation is strictly less than
	// or equal to the start generation, this slice has been
	// continuously assigned since the handle was created.
	return entry.Generation.Compare(h.start) <= 0
}

func (h *sliceKeyHandle) IncrementLoadBy(v float64) {
	if v <= 0 {
		return
	}
	select {
	case h.owner.loadCh <- loadIncrement{key: h.key, v: v}:
	default:
		// Drop on overflow; consistent with upstream behaviour of
		// shedding load increments when the consumer falls behind.
	}
}

func (h *sliceKeyHandle) Close() error { return nil }

func hexBytes(b []byte) string {
	const hextable = "0123456789abcdef"
	out := make([]byte, len(b)*2)
	for i, v := range b {
		out[i*2] = hextable[v>>4]
		out[i*2+1] = hextable[v&0x0f]
	}
	return string(out)
}
