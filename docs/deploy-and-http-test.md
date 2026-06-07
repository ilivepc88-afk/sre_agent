# MVP 部署与 HTTP 测试

## 1. 构建

在 Linux 服务器安装 Go 1.24+ 后执行：

```bash
go build -o bin/aiops-server ./cmd/server
go build -o bin/aiops-agent ./cmd/agent
```

如果使用本机已经打好的发布包：

```bash
unzip aiops-agent-mvp-linux-amd64.zip -d /opt/aiops-agent
chmod +x /opt/aiops-agent/bin/aiops-server
chmod +x /opt/aiops-agent/bin/aiops-agent
```

## 2. 启动 Server

```bash
cp configs/server.example.json configs/server.json
./bin/aiops-server -config configs/server.json
```

健康检查：

```bash
curl http://127.0.0.1:8080/healthz
```

Prometheus 风格指标：

```bash
curl http://127.0.0.1:8080/metrics
```

## 3. 启动 Agent

```bash
cp configs/agent.example.json configs/agent.json
vim configs/agent.json
```

确认：

- `server_url` 指向 Server 地址。
- `token` 与 `server.json` 中 `auth_token` 一致。
- `agent_id` 可以留空，默认使用 hostname。
- `report.register_path`、`report.heartbeat_path`、`report.metrics_path` 是 Agent 上报到 Server 的接口路径。
- `report.compression` 默认 `gzip`，如需调试明文请求可改为 `none`。
- `report.auth_header`、`report.auth_scheme` 控制认证头，默认输出 `Authorization: Bearer <token>`。
- `report.max_retries` 和 `report.retry_backoff_seconds` 控制上报失败后的重试。

启动：

```bash
./bin/aiops-agent -config configs/agent.json
```

Agent 自监控：

```bash
curl http://127.0.0.1:9108/metrics
```

Agent 健康检查：

```bash
curl http://127.0.0.1:9108/healthz
```

直接查看 Linux Collector 最近一次输出：

```bash
curl http://127.0.0.1:9108/api/v1/collectors/linux/latest
```

立即触发一次 Linux Collector 采集并输出 JSON：

```bash
curl http://127.0.0.1:9108/api/v1/collectors/linux/collect
```

立即触发采集，并把结果同时放入 Agent 上报队列：

```bash
curl 'http://127.0.0.1:9108/api/v1/collectors/linux/collect?enqueue=true'
```

Java Process Collector 也提供同样的直出接口：

```bash
curl http://127.0.0.1:9108/api/v1/collectors/java/latest
curl http://127.0.0.1:9108/api/v1/collectors/java/collect
```

## 3.1 systemd 部署

建议目录：

```bash
mkdir -p /opt/aiops-agent/bin /opt/aiops-agent/configs
cp bin/aiops-server /opt/aiops-agent/bin/
cp bin/aiops-agent /opt/aiops-agent/bin/
cp configs/server.example.json /opt/aiops-agent/configs/server.json
cp configs/agent.example.json /opt/aiops-agent/configs/agent.json
```

安装服务：

```bash
cp deploy/systemd/aiops-server.service /etc/systemd/system/
cp deploy/systemd/aiops-agent.service /etc/systemd/system/
systemctl daemon-reload
systemctl enable --now aiops-server
systemctl enable --now aiops-agent
```

查看日志：

```bash
journalctl -u aiops-server -f
journalctl -u aiops-agent -f
```

## 4. 手工 HTTP 上报测试

注册 Agent：

```bash
curl -X POST http://127.0.0.1:8080/api/v1/agents/register \
  -H 'Authorization: Bearer dev-token' \
  -H 'Content-Type: application/json' \
  -d '{
    "agent_id":"manual-agent-001",
    "hostname":"manual-node",
    "ip":"10.0.0.10",
    "os":"linux",
    "arch":"amd64",
    "version":"0.1.0"
  }'
```

心跳：

```bash
curl -X POST http://127.0.0.1:8080/api/v1/agents/heartbeat \
  -H 'Authorization: Bearer dev-token' \
  -H 'Content-Type: application/json' \
  -d '{
    "agent_id":"manual-agent-001",
    "timestamp":"2026-06-07T21:00:00+08:00",
    "version":"0.1.0",
    "plugins":[{"name":"linux","version":"0.1.0","status":"running"}]
  }'
```

上报 Linux 指标：

```bash
curl -X POST http://127.0.0.1:8080/api/v1/metrics/report \
  -H 'Authorization: Bearer dev-token' \
  -H 'Content-Type: application/json' \
  -d '{
    "agent_id":"manual-agent-001",
    "timestamp":"2026-06-07T21:00:00+08:00",
    "batch_id":"manual-batch-001",
    "metrics":[
      {
        "type":"linux",
        "name":"system_status",
        "timestamp":"2026-06-07T21:00:00+08:00",
        "data":{
          "host":"manual-node",
          "cpu":{"usage_percent":88.6},
          "memory":{"usage_percent":70.2},
          "load":{"load1":2.1,"load5":1.8,"load15":1.5},
          "disk":{"usage_percent":65.1},
          "network":{"rx_bytes":123456,"tx_bytes":654321},
          "process_count":231
        }
      }
    ]
  }'
```

## 5. 查询 API 测试

查询最新 Linux 指标：

```bash
curl -H 'Authorization: Bearer dev-token' \
  'http://127.0.0.1:8080/api/v1/query/linux/latest'
```

查询 CPU Top：

```bash
curl -H 'Authorization: Bearer dev-token' \
  'http://127.0.0.1:8080/api/v1/query/linux/top-cpu?minutes=10080&limit=10'
```

AI Gateway 查询：

```bash
curl -X POST http://127.0.0.1:8080/api/v1/ai/query \
  -H 'Authorization: Bearer dev-token' \
  -H 'Content-Type: application/json' \
  -d '{
    "question":"最近7天CPU最高的服务器有哪些？",
    "limit":10
  }'
```

## 6. 当前 MVP 说明

- Server 当前使用内存存储，重启后数据会丢失。
- Doris SQL 已提供在 `sql/doris_linux_metrics.sql`。
- 下一步可以把 `internal/server/store.go` 替换或扩展为 Doris 写入实现。
- Linux Collector 和 Java Collector 均基于 `/proc`，需要部署在 Linux 主机。
