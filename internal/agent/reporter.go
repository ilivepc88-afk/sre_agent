package agent

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"sre_agent/internal/common"
	"sre_agent/internal/config"
)

type Reporter struct {
	agentID string
	baseURL string
	token   string
	report  config.ReportConfig
	client  *http.Client
}

func NewReporter(cfg *config.AgentConfig) (*Reporter, error) {
	client, err := newHTTPClient(cfg)
	if err != nil {
		return nil, err
	}
	return &Reporter{
		agentID: cfg.AgentID,
		baseURL: cfg.ServerURL,
		token:   cfg.Token,
		report:  cfg.Report,
		client:  client,
	}, nil
}

func (r *Reporter) Register(ctx context.Context, req common.AgentRegisterRequest) error {
	return r.post(ctx, r.report.RegisterPath, req, nil)
}

func (r *Reporter) Heartbeat(ctx context.Context, req common.AgentHeartbeatRequest) error {
	return r.post(ctx, r.report.HeartbeatPath, req, nil)
}

func (r *Reporter) Report(ctx context.Context, metrics []common.Metric) error {
	if len(metrics) == 0 {
		return nil
	}
	req := common.MetricReportRequest{
		AgentID:   r.agentID,
		Timestamp: time.Now(),
		BatchID:   fmt.Sprintf("%s-%d", r.agentID, time.Now().UnixNano()),
		Metrics:   metrics,
	}
	return r.post(ctx, r.report.MetricsPath, req, nil)
}

func (r *Reporter) post(ctx context.Context, path string, payload any, out any) error {
	var lastErr error
	attempts := r.report.MaxRetries + 1
	for attempt := 1; attempt <= attempts; attempt++ {
		if err := r.postOnce(ctx, path, payload, out); err != nil {
			lastErr = err
			if attempt < attempts {
				timer := time.NewTimer(time.Duration(r.report.RetryBackoffSeconds) * time.Second)
				select {
				case <-ctx.Done():
					timer.Stop()
					return ctx.Err()
				case <-timer.C:
				}
				continue
			}
			return lastErr
		}
		return nil
	}
	return lastErr
}

func (r *Reporter) postOnce(ctx context.Context, path string, payload any, out any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	var body bytes.Buffer
	compression := strings.ToLower(r.report.Compression)
	switch compression {
	case "", "none":
		body.Write(raw)
	case "gzip":
		gz := gzip.NewWriter(&body)
		if _, err := gz.Write(raw); err != nil {
			return err
		}
		if err := gz.Close(); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unsupported report compression: %s", r.report.Compression)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, r.baseURL+path, &body)
	if err != nil {
		return err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if compression == "gzip" {
		httpReq.Header.Set("Content-Encoding", "gzip")
	}
	authValue := r.token
	if r.report.AuthScheme != "" {
		authValue = r.report.AuthScheme + " " + r.token
	}
	httpReq.Header.Set(r.report.AuthHeader, authValue)
	if r.report.AgentIDHeader != "" {
		httpReq.Header.Set(r.report.AgentIDHeader, r.agentID)
	}

	resp, err := r.client.Do(httpReq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("server returned %s: %s", resp.Status, string(respBody))
	}
	if out != nil && len(respBody) > 0 {
		if err := json.Unmarshal(respBody, out); err != nil {
			slog.Warn("decode response failed", "error", err)
		}
	}
	return nil
}

func newHTTPClient(cfg *config.AgentConfig) (*http.Client, error) {
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if cfg.TLS.InsecureSkipVerify {
		tlsCfg.InsecureSkipVerify = true
	}
	if cfg.TLS.CAFile != "" {
		ca, err := os.ReadFile(cfg.TLS.CAFile)
		if err != nil {
			return nil, err
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(ca) {
			return nil, fmt.Errorf("append ca file failed: %s", cfg.TLS.CAFile)
		}
		tlsCfg.RootCAs = pool
	}
	if cfg.TLS.CertFile != "" || cfg.TLS.KeyFile != "" {
		cert, err := tls.LoadX509KeyPair(cfg.TLS.CertFile, cfg.TLS.KeyFile)
		if err != nil {
			return nil, err
		}
		tlsCfg.Certificates = []tls.Certificate{cert}
	}

	return &http.Client{
		Timeout: time.Duration(cfg.Report.TimeoutSeconds) * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: tlsCfg,
		},
	}, nil
}
