package server

import (
	"sort"
	"strings"
	"sync"
	"time"

	"sre_agent/internal/common"
)

type Store struct {
	mu         sync.RWMutex
	maxMetrics int
	agents     map[string]common.AgentRegisterRequest
	heartbeats map[string]common.AgentHeartbeatRequest
	metrics    []common.StoredMetric
}

type CPUTopItem struct {
	AgentID    string    `json:"agent_id"`
	Host       string    `json:"host"`
	CPUUsage   float64   `json:"cpu_usage"`
	Timestamp  time.Time `json:"timestamp"`
	ReceivedAt time.Time `json:"received_at"`
}

func NewStore(maxMetrics int) *Store {
	return &Store{
		maxMetrics: maxMetrics,
		agents:     map[string]common.AgentRegisterRequest{},
		heartbeats: map[string]common.AgentHeartbeatRequest{},
		metrics:    make([]common.StoredMetric, 0, 1024),
	}
}

func (s *Store) Register(req common.AgentRegisterRequest) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.agents[req.AgentID] = req
}

func (s *Store) Heartbeat(req common.AgentHeartbeatRequest) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.heartbeats[req.AgentID] = req
}

func (s *Store) AddReport(req common.MetricReportRequest) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for _, metric := range req.Metrics {
		s.metrics = append(s.metrics, common.StoredMetric{
			AgentID:    req.AgentID,
			BatchID:    req.BatchID,
			ReceivedAt: now,
			Metric:     metric,
		})
	}
	if len(s.metrics) > s.maxMetrics {
		s.metrics = s.metrics[len(s.metrics)-s.maxMetrics:]
	}
	return len(req.Metrics)
}

func (s *Store) LatestLinux(host string) []common.StoredMetric {
	s.mu.RLock()
	defer s.mu.RUnlock()
	latest := map[string]common.StoredMetric{}
	for _, metric := range s.metrics {
		if metric.Type != "linux" {
			continue
		}
		metricHost := stringValue(metric.Data["host"])
		if host != "" && !strings.EqualFold(metricHost, host) && !strings.EqualFold(metric.AgentID, host) {
			continue
		}
		key := metric.AgentID
		if current, ok := latest[key]; !ok || metric.Timestamp.After(current.Timestamp) {
			latest[key] = metric
		}
	}
	out := make([]common.StoredMetric, 0, len(latest))
	for _, metric := range latest {
		out = append(out, metric)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].AgentID < out[j].AgentID
	})
	return out
}

func (s *Store) TopCPU(since time.Time, limit int) []CPUTopItem {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 {
		limit = 10
	}
	best := map[string]CPUTopItem{}
	for _, metric := range s.metrics {
		if metric.Type != "linux" || metric.Timestamp.Before(since) {
			continue
		}
		cpu, ok := metric.Data["cpu"].(map[string]any)
		if !ok {
			continue
		}
		usage := floatValue(cpu["usage_percent"])
		item := CPUTopItem{
			AgentID:    metric.AgentID,
			Host:       stringValue(metric.Data["host"]),
			CPUUsage:   usage,
			Timestamp:  metric.Timestamp,
			ReceivedAt: metric.ReceivedAt,
		}
		if current, ok := best[metric.AgentID]; !ok || usage > current.CPUUsage {
			best[metric.AgentID] = item
		}
	}
	out := make([]CPUTopItem, 0, len(best))
	for _, item := range best {
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CPUUsage > out[j].CPUUsage
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func (s *Store) Stats() map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return map[string]any{
		"agents":     len(s.agents),
		"heartbeats": len(s.heartbeats),
		"metrics":    len(s.metrics),
	}
}

func floatValue(v any) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case float32:
		return float64(t)
	case int:
		return float64(t)
	case int64:
		return float64(t)
	case uint64:
		return float64(t)
	default:
		return 0
	}
}

func stringValue(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}
