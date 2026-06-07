package common

import "time"

type APIResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type AgentRegisterRequest struct {
	AgentID  string `json:"agent_id"`
	Hostname string `json:"hostname"`
	IP       string `json:"ip"`
	OS       string `json:"os"`
	Arch     string `json:"arch"`
	Version  string `json:"version"`
}

type AgentHeartbeatRequest struct {
	AgentID   string         `json:"agent_id"`
	Timestamp time.Time      `json:"timestamp"`
	Version   string         `json:"version"`
	Plugins   []PluginStatus `json:"plugins"`
}

type PluginStatus struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Status  string `json:"status"`
}

type Metric struct {
	Type      string         `json:"type"`
	Name      string         `json:"name"`
	Timestamp time.Time      `json:"timestamp"`
	Data      map[string]any `json:"data"`
}

type MetricReportRequest struct {
	AgentID   string    `json:"agent_id"`
	Timestamp time.Time `json:"timestamp"`
	BatchID   string    `json:"batch_id"`
	Metrics   []Metric  `json:"metrics"`
}

type AIQueryRequest struct {
	Question  string `json:"question"`
	StartTime string `json:"start_time,omitempty"`
	EndTime   string `json:"end_time,omitempty"`
	Limit     int    `json:"limit,omitempty"`
}

type StoredMetric struct {
	AgentID    string    `json:"agent_id"`
	BatchID    string    `json:"batch_id"`
	ReceivedAt time.Time `json:"received_at"`
	Metric
}
