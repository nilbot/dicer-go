// Command dicer-assigner is the Dicer control-plane service.
//
// It reads per-target TargetConfig YAML files from --target-config-dir,
// listens on --rpc-port (default 24500) for /v1/dicer endpoints, and
// serves HTTP /metrics and /healthz on --info-port (default 7777).
//
// Optional etcd-backed durable storage is selected with --etcd; an empty
// value selects the in-process Memory store.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/nilbot/dicer-go/internal/assigner"
	"github.com/nilbot/dicer-go/internal/config"
	"github.com/nilbot/dicer-go/internal/metrics"
	"github.com/nilbot/dicer-go/internal/store"
)

func main() {
	var (
		rpcPort       = flag.Int("rpc-port", 24500, "gRPC/HTTP port (databricks.dicer.assigner.rpc.port)")
		infoPort      = flag.Int("info-port", 7777, "HTTP info/metrics port")
		targetCfgDir  = flag.String("target-config-dir", "/app/config/target_config", "directory of <target>.yaml TargetConfig files")
		advCfgDir     = flag.String("advanced-config-dir", "/app/config/advanced_config", "directory of advanced overrides (reserved)")
		etcdEndpoints = flag.String("etcd", "", "comma-separated etcd endpoints; empty selects in-memory store")
		location      = flag.String("location", getenv("LOCATION", ""), "kubernetes-cluster:<env>/<cloud>/<domain>/<region>/<cluster-type>/<instance>")
		logLevel      = flag.String("log-level", "info", "debug|info|warn|error")
		tickInterval  = flag.Duration("tick", 2*time.Second, "assignment generator tick interval")
		hbTTL         = flag.Duration("heartbeat-ttl", 15*time.Second, "how long a heartbeat keeps a resource healthy")
	)
	flag.Parse()

	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: parseLevel(*logLevel)})))
	logger := slog.Default()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	loaded, err := config.LoadDir(*targetCfgDir, *advCfgDir, *location)
	if err != nil {
		logger.Error("load target configs", "err", err)
		os.Exit(1)
	}
	logger.Info("loaded target configs",
		"count", len(loaded),
		"dir", *targetCfgDir)
	for name, l := range loaded {
		logger.Info("target", "name", name, "owner", l.Raw.OwnerTeamName,
			"max_load_hint", l.Active.PrimaryRateMetric.MaxLoadHint,
			"imbalance", l.Active.PrimaryRateMetric.ImbalanceToleranceHint)
	}

	var st store.Store
	if *etcdEndpoints == "" {
		st = store.NewMemory()
	} else {
		st, err = store.NewEtcd(ctx, splitCSV(*etcdEndpoints))
		if err != nil {
			logger.Error("etcd dial", "err", err)
			os.Exit(1)
		}
	}
	defer st.Close()

	reg := metrics.NewRegistry(true)

	a, err := assigner.New(assigner.Options{
		Store:          st,
		Targets:        loaded,
		Location:       *location,
		Metrics:        reg,
		Logger:         logger,
		GenerationTick: *tickInterval,
		HeartbeatTTL:   *hbTTL,
	})
	if err != nil {
		logger.Error("new assigner", "err", err)
		os.Exit(1)
	}

	errCh := make(chan error, 3)
	go func() { errCh <- a.ServeRPC(ctx, *rpcPort) }()
	go func() { errCh <- serveInfo(ctx, *infoPort, a) }()
	go func() { errCh <- a.Run(ctx) }()

	var lastErr error
	for i := 0; i < 3; i++ {
		if err := <-errCh; err != nil && !errors.Is(err, context.Canceled) {
			lastErr = err
		}
	}
	if lastErr != nil {
		logger.Error("assigner exited", "err", lastErr)
		os.Exit(1)
	}
}

func parseLevel(s string) slog.Level {
	var l slog.Level
	_ = l.UnmarshalText([]byte(s))
	return l
}

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func splitCSV(s string) []string {
	if s == "" {
		return nil
	}
	parts := []string{}
	cur := ""
	for i := 0; i < len(s); i++ {
		if s[i] == ',' {
			if cur != "" {
				parts = append(parts, cur)
			}
			cur = ""
			continue
		}
		cur += string(s[i])
	}
	if cur != "" {
		parts = append(parts, cur)
	}
	return parts
}

func serveInfo(ctx context.Context, port int, a *assigner.Assigner) error {
	mux := http.NewServeMux()
	mux.Handle("/metrics", a.MetricsHandler())
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("/readyz", a.ReadyzHandler)
	srv := &http.Server{Addr: fmt.Sprintf(":%d", port), Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { <-ctx.Done(); _ = srv.Shutdown(context.Background()) }()
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
