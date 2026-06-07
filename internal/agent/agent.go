package agent

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"sre_agent/internal/collector"
	"sre_agent/internal/collector/java"
	"sre_agent/internal/collector/linux"
	"sre_agent/internal/common"
	"sre_agent/internal/config"
)

const agentVersion = "0.1.0"

type Agent struct {
	cfg        *config.AgentConfig
	buffer     *Buffer
	reporter   *Reporter
	collectors []collector.Collector
	latestMu   sync.RWMutex
	latest     map[string][]common.Metric

	collected atomic.Uint64
	reported  atomic.Uint64
	failed    atomic.Uint64
}

func New(cfg *config.AgentConfig) (*Agent, error) {
	reporter, err := NewReporter(cfg)
	if err != nil {
		return nil, err
	}

	app := &Agent{
		cfg:      cfg,
		buffer:   NewBuffer(cfg.Buffer.Capacity),
		reporter: reporter,
		latest:   map[string][]common.Metric{},
	}

	if c, ok := cfg.Collectors["linux"]; ok && c.Enabled {
		app.collectors = append(app.collectors, linux.New())
	}
	if c, ok := cfg.Collectors["java"]; ok && c.Enabled {
		app.collectors = append(app.collectors, java.New())
	}
	return app, nil
}

func (a *Agent) Run(ctx context.Context) error {
	for _, c := range a.collectors {
		if err := c.Init(ctx, a.cfg.Collectors[c.Name()]); err != nil {
			return fmt.Errorf("init collector %s: %w", c.Name(), err)
		}
	}

	if err := a.register(ctx); err != nil {
		slog.Warn("register failed, agent will continue and retry through heartbeat/report", "error", err)
	}

	var wg sync.WaitGroup
	a.startMetricsServer(ctx, &wg)

	for _, c := range a.collectors {
		c := c
		wg.Add(1)
		go func() {
			defer wg.Done()
			a.runCollector(ctx, c)
		}()
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		a.runReporter(ctx)
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		a.runHeartbeat(ctx)
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, c := range a.collectors {
		_ = c.Shutdown(shutdownCtx)
	}
	wg.Wait()
	return nil
}

func (a *Agent) register(ctx context.Context) error {
	host, _ := os.Hostname()
	req := common.AgentRegisterRequest{
		AgentID:  a.cfg.AgentID,
		Hostname: host,
		IP:       firstNonLoopbackIP(),
		OS:       runtime.GOOS,
		Arch:     runtime.GOARCH,
		Version:  agentVersion,
	}
	return a.reporter.Register(ctx, req)
}

func (a *Agent) runCollector(ctx context.Context, c collector.Collector) {
	interval := a.cfg.Collectors[c.Name()].Interval()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	a.collectOnce(ctx, c)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.collectOnce(ctx, c)
		}
	}
}

func (a *Agent) collectOnce(ctx context.Context, c collector.Collector) {
	collectCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	metrics, err := c.Collect(collectCtx)
	if err != nil {
		a.failed.Add(1)
		slog.Warn("collector failed", "collector", c.Name(), "error", err)
		return
	}
	for _, metric := range metrics {
		a.buffer.Add(metric)
		a.collected.Add(1)
	}
	a.storeLatest(c.Name(), metrics)
}

func (a *Agent) runReporter(ctx context.Context) {
	interval := time.Duration(a.cfg.Report.IntervalSeconds) * time.Second
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			a.flush(context.Background())
			return
		case <-ticker.C:
			a.flush(ctx)
		}
	}
}

func (a *Agent) flush(ctx context.Context) {
	metrics := a.buffer.Drain(a.cfg.Report.BatchSize)
	if len(metrics) == 0 {
		return
	}
	if err := a.reporter.Report(ctx, metrics); err != nil {
		a.failed.Add(1)
		slog.Warn("report metrics failed", "count", len(metrics), "error", err)
		for _, metric := range metrics {
			a.buffer.Add(metric)
		}
		return
	}
	a.reported.Add(uint64(len(metrics)))
}

func (a *Agent) runHeartbeat(ctx context.Context) {
	interval := time.Duration(a.cfg.Heartbeat.IntervalSeconds) * time.Second
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	a.sendHeartbeat(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.sendHeartbeat(ctx)
		}
	}
}

func (a *Agent) sendHeartbeat(ctx context.Context) {
	plugins := make([]common.PluginStatus, 0, len(a.collectors))
	for _, c := range a.collectors {
		plugins = append(plugins, common.PluginStatus{Name: c.Name(), Version: c.Version(), Status: "running"})
	}
	req := common.AgentHeartbeatRequest{
		AgentID:   a.cfg.AgentID,
		Timestamp: time.Now(),
		Version:   agentVersion,
		Plugins:   plugins,
	}
	if err := a.reporter.Heartbeat(ctx, req); err != nil {
		a.failed.Add(1)
		slog.Warn("heartbeat failed", "error", err)
	}
}

func (a *Agent) startMetricsServer(ctx context.Context, wg *sync.WaitGroup) {
	if a.cfg.MetricsListen == "" {
		return
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		common.WriteOK(w, map[string]any{"status": "ok", "agent_id": a.cfg.AgentID, "time": time.Now()})
	})
	mux.HandleFunc("/metrics", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		fmt.Fprintf(w, "aiops_agent_buffer_len %d\n", a.buffer.Len())
		fmt.Fprintf(w, "aiops_agent_metrics_collected_total %d\n", a.collected.Load())
		fmt.Fprintf(w, "aiops_agent_metrics_reported_total %d\n", a.reported.Load())
		fmt.Fprintf(w, "aiops_agent_errors_total %d\n", a.failed.Load())
		fmt.Fprintf(w, "aiops_agent_buffer_dropped_total %d\n", a.buffer.Dropped())
	})
	mux.HandleFunc("/api/v1/collectors/linux/latest", func(w http.ResponseWriter, r *http.Request) {
		a.handleCollectorLatest(w, "linux")
	})
	mux.HandleFunc("/api/v1/collectors/java/latest", func(w http.ResponseWriter, r *http.Request) {
		a.handleCollectorLatest(w, "java")
	})
	mux.HandleFunc("/api/v1/collectors/linux/collect", func(w http.ResponseWriter, r *http.Request) {
		a.handleCollectorCollect(w, r, "linux")
	})
	mux.HandleFunc("/api/v1/collectors/java/collect", func(w http.ResponseWriter, r *http.Request) {
		a.handleCollectorCollect(w, r, "java")
	})
	server := &http.Server{Addr: a.cfg.MetricsListen, Handler: mux, ReadHeaderTimeout: 5 * time.Second}

	wg.Add(1)
	go func() {
		defer wg.Done()
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		slog.Info("agent metrics server listening", "addr", a.cfg.MetricsListen)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Warn("agent metrics server stopped", "error", err)
		}
	}()
}

func (a *Agent) storeLatest(name string, metrics []common.Metric) {
	if len(metrics) == 0 {
		return
	}
	copied := make([]common.Metric, len(metrics))
	copy(copied, metrics)
	a.latestMu.Lock()
	defer a.latestMu.Unlock()
	a.latest[name] = copied
}

func (a *Agent) handleCollectorLatest(w http.ResponseWriter, name string) {
	a.latestMu.RLock()
	metrics := a.latest[name]
	a.latestMu.RUnlock()
	if len(metrics) == 0 {
		common.WriteError(w, http.StatusNotFound, "collector has no collected data yet")
		return
	}
	common.WriteOK(w, map[string]any{"collector": name, "metrics": metrics})
}

func (a *Agent) handleCollectorCollect(w http.ResponseWriter, r *http.Request, name string) {
	c := a.findCollector(name)
	if c == nil {
		common.WriteError(w, http.StatusNotFound, "collector not enabled")
		return
	}

	collectCtx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	metrics, err := c.Collect(collectCtx)
	if err != nil {
		a.failed.Add(1)
		common.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	a.storeLatest(name, metrics)
	if r.URL.Query().Get("enqueue") == "true" {
		for _, metric := range metrics {
			a.buffer.Add(metric)
			a.collected.Add(1)
		}
	}
	common.WriteOK(w, map[string]any{"collector": name, "metrics": metrics})
}

func (a *Agent) findCollector(name string) collector.Collector {
	for _, c := range a.collectors {
		if c.Name() == name {
			return c
		}
	}
	return nil
}

func firstNonLoopbackIP() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || ip.IsLoopback() {
				continue
			}
			if v4 := ip.To4(); v4 != nil {
				return v4.String()
			}
		}
	}
	return ""
}
