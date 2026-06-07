package server

import (
	"net/http"
	"strings"
	"time"

	"sre_agent/internal/common"
)

func (s *Server) handleAIQuery(w http.ResponseWriter, r *http.Request) {
	var req common.AIQueryRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	question := strings.ToLower(req.Question)
	limit := req.Limit
	if limit <= 0 {
		limit = 10
	}

	switch {
	case strings.Contains(question, "cpu") || strings.Contains(req.Question, "CPU"):
		since := parseQueryStart(req.StartTime, 7*24*time.Hour)
		items := s.store.TopCPU(since, limit)
		common.WriteOK(w, map[string]any{
			"intent":      "linux_cpu_top",
			"explain":     "按时间窗口内每台主机的最高 CPU 使用率排序。",
			"time_window": map[string]any{"start": since, "end": time.Now()},
			"items":       items,
		})
	case strings.Contains(question, "linux") || strings.Contains(req.Question, "服务器"):
		items := s.store.LatestLinux("")
		common.WriteOK(w, map[string]any{
			"intent":  "linux_latest",
			"explain": "返回每台 Agent 最近一次 Linux 采集结果。",
			"items":   items,
		})
	default:
		common.WriteOK(w, map[string]any{
			"intent": "unsupported_in_mvp",
			"supported_questions": []string{
				"最近7天CPU最高的服务器有哪些？",
				"查看所有服务器最新 Linux 指标",
			},
		})
	}
}

func parseQueryStart(raw string, fallback time.Duration) time.Time {
	if raw == "" {
		return time.Now().Add(-fallback)
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t
	}
	return time.Now().Add(-fallback)
}
