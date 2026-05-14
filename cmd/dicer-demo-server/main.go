// Command dicer-demo-server is the upstream `dicer-demo-server`
// equivalent: a sample sharded service exposing a tiny key-value cache
// over HTTP. It uses the [client.Slicelet] to participate in Dicer
// assignments and rejects requests for keys it does not own.
//
// API:
//
//	GET  /kv/{int}      → 200 OK + value | 404 not assigned | 404 not found
//	POST /kv/{int}      body=value (text) → 204 No Content | 404 not assigned
//	DEL  /kv/{int}      → 204 No Content | 404 not assigned
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/nilbot/dicer-go/internal/client"
	"github.com/nilbot/dicer-go/internal/metrics"
	"github.com/nilbot/dicer-go/pkg/dicer"
)

func main() {
	var (
		target       = flag.String("target", "demo", "Dicer target name")
		assignerHost = flag.String("assigner", "localhost:24500", "Assigner host:port")
		rpcPort      = flag.Int("rpc-port", 24510, "slicelet RPC port (databricks.dicer.slicelet.rpc.port)")
		kvPort       = flag.Int("kv-port", 8080, "demo KV HTTP port")
		logLevel     = flag.String("log-level", "info", "debug|info|warn|error")
		podIP        = flag.String("pod-ip", getenv("POD_IP", "127.0.0.1"), "POD_IP")
		podUID       = flag.String("pod-uid", getenv("POD_UID", fmt.Sprintf("uid-%d", time.Now().UnixNano())), "POD_UID")
		location     = flag.String("location", getenv("LOCATION", ""), "LOCATION")
	)
	flag.Parse()

	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: parseLevel(*logLevel)})))
	logger := slog.Default()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	reg := metrics.NewRegistry(false)
	sl, err := client.NewSlicelet(dicer.SliceletConfig{
		TargetName:   *target,
		AssignerHost: *assignerHost,
		RPCPort:      *rpcPort,
		PodIP:        *podIP,
		PodUID:       *podUID,
		Location:     *location,
	}, reg, logger)
	if err != nil {
		logger.Error("NewSlicelet", "err", err)
		os.Exit(1)
	}
	if err := sl.Start(ctx, *rpcPort, nil); err != nil {
		logger.Error("Start", "err", err)
		os.Exit(1)
	}
	defer sl.Stop()

	store := &kvStore{m: make(map[int64]string)}
	srv := &http.Server{
		Addr:              fmt.Sprintf(":%d", *kvPort),
		Handler:           kvHandler(sl, store, logger),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
	}()
	logger.Info("dicer-demo-server starting",
		"target", *target,
		"slicelet_rpc", *rpcPort,
		"kv_port", *kvPort,
		"squid", sl.Squid().String())
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		logger.Error("kv server exited", "err", err)
		os.Exit(1)
	}
}

type kvStore struct {
	mu sync.RWMutex
	m  map[int64]string
}

func kvHandler(sl *client.Slicelet, store *kvStore, logger *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/kv/"), "/", 2)
		if len(parts) < 1 || parts[0] == "" {
			http.Error(w, "expected /kv/{int}", http.StatusBadRequest)
			return
		}
		key, err := strconv.ParseInt(parts[0], 10, 64)
		if err != nil {
			http.Error(w, "non-integer key", http.StatusBadRequest)
			return
		}
		// Hash the key to a SliceKey using the canonical fingerprint
		// builder. Same code path as a Dicer Clerk would use, so the
		// answer agrees with the routing decision.
		sk := dicer.NewFingerprintBuilder().PutInt64(key).Build()
		handle := sl.CreateHandle(sk)
		defer handle.Close()
		handle.IncrementLoadBy(1.0)
		if !handle.IsAssignedContinuously() {
			w.Header().Set("X-Dicer-Owns", "no")
			http.Error(w, "this pod is not assigned key "+parts[0], http.StatusNotFound)
			return
		}
		switch r.Method {
		case http.MethodGet:
			store.mu.RLock()
			v, ok := store.m[key]
			store.mu.RUnlock()
			if !ok {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte(v))
		case http.MethodPost, http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			store.mu.Lock()
			store.m[key] = string(body)
			store.mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		case http.MethodDelete:
			store.mu.Lock()
			delete(store.m, key)
			store.mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
		_ = logger
	})
}

func parseLevel(s string) slog.Level {
	var l slog.Level
	_ = l.UnmarshalText([]byte(s))
	return l
}

func getenv(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}
