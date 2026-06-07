package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

type AgentConfig struct {
	AgentID       string                     `json:"agent_id"`
	ServerURL     string                     `json:"server_url"`
	Token         string                     `json:"token"`
	MetricsListen string                     `json:"metrics_listen"`
	Report        ReportConfig               `json:"report"`
	Heartbeat     HeartbeatConfig            `json:"heartbeat"`
	Buffer        BufferConfig               `json:"buffer"`
	TLS           TLSConfig                  `json:"tls"`
	Collectors    map[string]CollectorConfig `json:"collectors"`
}

type ReportConfig struct {
	IntervalSeconds     int    `json:"interval_seconds"`
	BatchSize           int    `json:"batch_size"`
	TimeoutSeconds      int    `json:"timeout_seconds"`
	RegisterPath        string `json:"register_path"`
	HeartbeatPath       string `json:"heartbeat_path"`
	MetricsPath         string `json:"metrics_path"`
	Compression         string `json:"compression"`
	AuthHeader          string `json:"auth_header"`
	AuthScheme          string `json:"auth_scheme"`
	AgentIDHeader       string `json:"agent_id_header"`
	MaxRetries          int    `json:"max_retries"`
	RetryBackoffSeconds int    `json:"retry_backoff_seconds"`
}

type HeartbeatConfig struct {
	IntervalSeconds int `json:"interval_seconds"`
}

type BufferConfig struct {
	Capacity int `json:"capacity"`
}

type TLSConfig struct {
	InsecureSkipVerify bool   `json:"insecure_skip_verify"`
	CAFile             string `json:"ca_file"`
	CertFile           string `json:"cert_file"`
	KeyFile            string `json:"key_file"`
}

type CollectorConfig struct {
	Enabled            bool `json:"enabled"`
	IntervalSeconds    int  `json:"interval_seconds"`
	ProcessSampleLimit int  `json:"process_sample_limit"`
}

type ServerConfig struct {
	Listen    string              `json:"listen"`
	AuthToken string              `json:"auth_token"`
	Storage   ServerStorageConfig `json:"storage"`
}

type ServerStorageConfig struct {
	MaxMetrics int `json:"max_metrics"`
}

func LoadAgentConfig(path string) (*AgentConfig, error) {
	cfg := &AgentConfig{
		ServerURL:     "http://127.0.0.1:8080",
		Token:         "dev-token",
		MetricsListen: ":9108",
		Report: ReportConfig{
			IntervalSeconds:     10,
			BatchSize:           50,
			TimeoutSeconds:      5,
			RegisterPath:        "/api/v1/agents/register",
			HeartbeatPath:       "/api/v1/agents/heartbeat",
			MetricsPath:         "/api/v1/metrics/report",
			Compression:         "gzip",
			AuthHeader:          "Authorization",
			AuthScheme:          "Bearer",
			AgentIDHeader:       "X-Agent-ID",
			MaxRetries:          1,
			RetryBackoffSeconds: 2,
		},
		Heartbeat: HeartbeatConfig{IntervalSeconds: 15},
		Buffer:    BufferConfig{Capacity: 10000},
		Collectors: map[string]CollectorConfig{
			"linux": {Enabled: true, IntervalSeconds: 10, ProcessSampleLimit: 20},
			"java":  {Enabled: true, IntervalSeconds: 30, ProcessSampleLimit: 200},
		},
	}

	if err := readJSON(path, cfg); err != nil {
		return nil, err
	}
	if cfg.AgentID == "" {
		host, _ := os.Hostname()
		cfg.AgentID = host
	}
	cfg.ServerURL = strings.TrimRight(cfg.ServerURL, "/")
	if cfg.ServerURL == "" {
		return nil, errors.New("server_url is required")
	}
	if cfg.Token == "" {
		return nil, errors.New("token is required")
	}
	if cfg.Buffer.Capacity <= 0 {
		cfg.Buffer.Capacity = 10000
	}
	if cfg.Report.BatchSize <= 0 {
		cfg.Report.BatchSize = 50
	}
	if cfg.Report.IntervalSeconds <= 0 {
		cfg.Report.IntervalSeconds = 10
	}
	if cfg.Report.TimeoutSeconds <= 0 {
		cfg.Report.TimeoutSeconds = 5
	}
	if cfg.Report.RegisterPath == "" {
		cfg.Report.RegisterPath = "/api/v1/agents/register"
	}
	if cfg.Report.HeartbeatPath == "" {
		cfg.Report.HeartbeatPath = "/api/v1/agents/heartbeat"
	}
	if cfg.Report.MetricsPath == "" {
		cfg.Report.MetricsPath = "/api/v1/metrics/report"
	}
	if cfg.Report.Compression == "" {
		cfg.Report.Compression = "gzip"
	}
	if cfg.Report.AuthHeader == "" {
		cfg.Report.AuthHeader = "Authorization"
	}
	if cfg.Report.AuthScheme == "" {
		cfg.Report.AuthScheme = "Bearer"
	}
	if cfg.Report.AgentIDHeader == "" {
		cfg.Report.AgentIDHeader = "X-Agent-ID"
	}
	if cfg.Report.MaxRetries < 0 {
		cfg.Report.MaxRetries = 0
	}
	if cfg.Report.RetryBackoffSeconds <= 0 {
		cfg.Report.RetryBackoffSeconds = 2
	}
	if cfg.Heartbeat.IntervalSeconds <= 0 {
		cfg.Heartbeat.IntervalSeconds = 15
	}
	return cfg, nil
}

func LoadServerConfig(path string) (*ServerConfig, error) {
	cfg := &ServerConfig{
		Listen:    ":8080",
		AuthToken: "dev-token",
		Storage:   ServerStorageConfig{MaxMetrics: 100000},
	}
	if err := readJSON(path, cfg); err != nil {
		return nil, err
	}
	if cfg.Listen == "" {
		cfg.Listen = ":8080"
	}
	if cfg.AuthToken == "" {
		return nil, errors.New("auth_token is required")
	}
	if cfg.Storage.MaxMetrics <= 0 {
		cfg.Storage.MaxMetrics = 100000
	}
	return cfg, nil
}

func (c CollectorConfig) Interval() time.Duration {
	if c.IntervalSeconds <= 0 {
		return time.Minute
	}
	return time.Duration(c.IntervalSeconds) * time.Second
}

func readJSON(path string, target any) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open config %s: %w", path, err)
	}
	defer file.Close()

	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("decode config %s: %w", path, err)
	}
	return nil
}
