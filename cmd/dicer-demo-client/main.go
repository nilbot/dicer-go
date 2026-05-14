// Command dicer-demo-client exercises a Clerk against the demo KV
// service. It loops: pick a random integer key, look up the assigned
// pod via the Clerk, issue an HTTP GET/PUT to that pod, print the
// result. Useful for verifying the end-to-end loop locally.
package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"math/rand"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/nilbot/dicer-go/internal/client"
	"github.com/nilbot/dicer-go/internal/metrics"
	"github.com/nilbot/dicer-go/pkg/dicer"
)

func main() {
	var (
		target       = flag.String("target", "demo", "Dicer target name")
		sliceletHost = flag.String("slicelet", "localhost:24510", "bootstrap Slicelet host:port")
		assignerHost = flag.String("assigner", "localhost:24500", "fallback Assigner host:port")
		count        = flag.Int("requests", 20, "number of requests to issue")
		mode         = flag.String("mode", "put-get", "put-get | get")
		logLevel     = flag.String("log-level", "info", "debug|info|warn|error")
	)
	flag.Parse()

	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: parseLevel(*logLevel)})))
	logger := slog.Default()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	reg := metrics.NewRegistry(false)
	clerk, err := client.NewClerk(dicer.ClerkConfig{
		TargetName:   *target,
		SliceletHost: *sliceletHost,
		AssignerHost: *assignerHost,
	}, reg, logger)
	if err != nil {
		logger.Error("NewClerk", "err", err)
		os.Exit(1)
	}
	defer clerk.Close()

	awaitCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := clerk.AwaitReady(awaitCtx); err != nil {
		logger.Error("clerk not ready in time", "err", err)
		os.Exit(1)
	}
	logger.Info("clerk ready")

	httpc := &http.Client{Timeout: 5 * time.Second}
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	for i := 0; i < *count; i++ {
		key := int64(rng.Intn(10000))
		sk := dicer.NewFingerprintBuilder().PutInt64(key).Build()
		squid, ok := clerk.SquidForKey(ctx, sk)
		if !ok {
			logger.Warn("no assignment for key", "key", key)
			continue
		}
		base := sliceletHostFromSquid(squid)
		switch *mode {
		case "put-get":
			val := fmt.Sprintf("v%d", i)
			doPut(httpc, base, key, val, logger)
			got := doGet(httpc, base, key, logger)
			match := got == val
			logger.Info("request", "key", key, "owner", squid.Address.URI, "put", val, "got", got, "match", match)
		case "get":
			got := doGet(httpc, base, key, logger)
			logger.Info("request", "key", key, "owner", squid.Address.URI, "got", got)
		default:
			logger.Error("unknown mode", "mode", *mode)
			os.Exit(2)
		}
	}
}

// sliceletHostFromSquid extracts the http base URL from a squid whose
// address is of the form "dicer://<ip>:<rpc-port>". The demo KV
// service is assumed to run on +1 port from rpc, matching the dev-mode
// quick-start in the README.
func sliceletHostFromSquid(s dicer.Squid) string {
	// Best-effort parsing — the demo deploys with rpc=24510 and kv=8080,
	// so the URI alone is not enough to figure out the kv port. Read
	// from an env-var override or fall back to the assumption that all
	// pods serve KV on the same flag-configured port. For the local
	// quick-start we assume KV is on 8080 + (rpc - 24510) so multiple
	// pods can be launched on a single host without clashing.
	u, _ := parseDicerURI(s.Address.URI)
	if u == nil {
		return "http://" + s.Address.URI
	}
	host := u.Host
	if host == "" {
		host = "127.0.0.1"
	}
	parts := strings.SplitN(host, ":", 2)
	ip := parts[0]
	rpcPort := 24510
	if len(parts) == 2 {
		fmt.Sscanf(parts[1], "%d", &rpcPort)
	}
	kvPort := 8080 + (rpcPort - 24510)
	return fmt.Sprintf("http://%s:%d", ip, kvPort)
}

func parseDicerURI(s string) (*url.URL, error) {
	if strings.HasPrefix(s, "dicer://") {
		s = "http://" + strings.TrimPrefix(s, "dicer://")
	}
	return url.Parse(s)
}

func doPut(httpc *http.Client, base string, key int64, val string, logger *slog.Logger) {
	url := fmt.Sprintf("%s/kv/%d", base, key)
	req, err := http.NewRequest(http.MethodPut, url, bytes.NewReader([]byte(val)))
	if err != nil {
		logger.Warn("PUT", "err", err)
		return
	}
	resp, err := httpc.Do(req)
	if err != nil {
		logger.Warn("PUT", "err", err)
		return
	}
	_ = resp.Body.Close()
}

func doGet(httpc *http.Client, base string, key int64, logger *slog.Logger) string {
	url := fmt.Sprintf("%s/kv/%d", base, key)
	resp, err := httpc.Get(url)
	if err != nil {
		logger.Warn("GET", "err", err)
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	body, _ := io.ReadAll(resp.Body)
	return string(body)
}

func parseLevel(s string) slog.Level {
	var l slog.Level
	_ = l.UnmarshalText([]byte(s))
	return l
}
