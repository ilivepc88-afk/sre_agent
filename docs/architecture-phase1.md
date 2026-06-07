# 企业级 AIOps Agent 总体架构设计

> 第一阶段架构基线。当前版本明确不引入 Kafka / Pulsar，也不引入 Flink / Aggregator 清洗链路。Flink 仅作为被监控对象采集，不作为数据处理链路组件。

## 1. 总体目标

设计一个企业级 AIOps Agent 系统，用于生产环境运行数据自动采集、统一上报、集中存储，并为后续 AI 运维分析和 MCP 实时诊断提供数据基础。

适用规模：

- 100~1000 台 Linux 服务器
- Kubernetes 集群
- MySQL
- Doris
- Redis
- Flink
- SeaTunnel
- Java 应用
- 后续接入 MCP 和 AI 运维分析平台

核心链路：

```text
Agent
  ↓
Ingestion Server
  ↓
Doris / ClickHouse
  ↓
AI 分析平台
  ↓
MCP 实时诊断
```

## 2. 系统总体架构图

```mermaid
flowchart TD
    subgraph Host["Linux / Kubernetes Node"]
        Agent["AIOps Agent<br/>Go 开发<br/><50MB Memory<br/><1% CPU"]
        LinuxCollector["Linux Collector"]
        JavaCollector["Java Collector"]
        DockerCollector["Docker Collector"]
        MySQLCollector["MySQL Collector"]
        K8SCollector["K8S Collector"]
        DorisCollector["Doris Collector"]
        FlinkCollector["Flink Collector"]
        SeaTunnelCollector["SeaTunnel Collector"]

        Agent --> LinuxCollector
        Agent --> JavaCollector
        Agent --> DockerCollector
        Agent --> MySQLCollector
        Agent --> K8SCollector
        Agent --> DorisCollector
        Agent --> FlinkCollector
        Agent --> SeaTunnelCollector
    end

    subgraph ControlPlane["控制面"]
        ConfigCenter["配置中心"]
        PluginRepo["插件仓库"]
        AgentManager["Agent 管理服务"]
        AuthService["认证与证书服务"]
    end

    subgraph DataPlane["数据接入层"]
        IngestionServer["Ingestion Server<br/>接收 Agent 数据<br/>校验 / 限流 / 批量写入"]
        HeartbeatServer["Heartbeat Server"]
        MetricAPI["Metric API"]
    end

    subgraph Storage["存储层"]
        Doris["Doris<br/>指标 / 事件 / 资产"]
        ClickHouse["ClickHouse 可选<br/>高频时序指标"]
        ObjectStorage["对象存储<br/>日志片段 / 诊断快照"]
    end

    subgraph AI["AI 运维分析层"]
        AIGateway["AI Gateway"]
        RCA["根因分析"]
        Capacity["容量预测"]
        Risk["风险识别"]
        MCP["MCP Tools<br/>实时诊断接口"]
    end

    ConfigCenter --> Agent
    PluginRepo --> Agent
    AgentManager --> Agent
    AuthService --> Agent

    Agent -->|HTTPS/gRPC + TLS| IngestionServer
    Agent -->|Heartbeat| HeartbeatServer

    IngestionServer --> Doris
    IngestionServer --> ClickHouse
    IngestionServer --> ObjectStorage

    Doris --> AIGateway
    ClickHouse --> AIGateway
    ObjectStorage --> AIGateway

    AIGateway --> RCA
    AIGateway --> Capacity
    AIGateway --> Risk
    AIGateway --> MCP
```

## 3. 模块划分

### Agent 端模块

| 模块 | 说明 |
|---|---|
| Core Runtime | Agent 主进程，负责生命周期、插件调度、资源控制 |
| Config Loader | 加载本地配置和远程配置中心配置 |
| Plugin Manager | 插件注册、加载、启停、版本管理 |
| Scheduler | 定时采集调度，支持不同插件不同采集周期 |
| Collector Plugins | Linux、Java、K8S、MySQL、Doris、Redis、Flink 等采集插件 |
| Buffer Queue | 本地内存队列，支持批量上报和失败重试 |
| Reporter | HTTP/gRPC 上报模块，支持 TLS |
| Heartbeat | Agent 心跳、状态、版本、插件状态上报 |
| Metrics Exporter | 暴露 Agent 自身 Prometheus 指标 |
| Logger | 本地日志，支持滚动和级别配置 |
| Upgrade Manager | Agent 热更新、插件热更新、回滚 |

### Server 端模块

| 模块 | 说明 |
|---|---|
| Ingestion Server | 接收 Agent 数据，上报认证、数据校验、限流、批量写入 |
| Agent Manager | 管理 Agent 注册、在线状态、版本、插件状态 |
| Config Center | 管理采集配置、采集周期、插件开关 |
| Plugin Repository | 管理插件包、版本、签名 |
| Auth Service | 管理 Agent 身份、Token、证书 |
| Query API | 给 AI 平台和 MCP 提供数据查询接口 |
| Alert API | 接收和查询告警事件 |

## 4. 数据流设计

```text
1. Agent 启动
2. 加载本地配置
3. 向控制面注册 Agent
4. 拉取远程配置
5. 加载采集插件
6. Scheduler 按周期触发 Collector
7. Collector 采集 Linux / K8S / MySQL / Java / Doris 等数据
8. 数据写入本地 Buffer Queue
9. Reporter 批量上报到 Ingestion Server
10. Ingestion Server 校验数据格式和 Agent 身份
11. 批量写入 Doris / ClickHouse
12. AI Gateway 查询指标、事件、资产数据
13. MCP Tool 支持实时诊断和交互式运维分析
```

## 5. 存储设计

建议使用 Doris 作为主存储，ClickHouse 作为可选高频时序指标存储。

| 数据类型 | 存储位置 | 说明 |
|---|---|---|
| Linux 指标 | Doris | CPU、内存、磁盘、网络、进程 |
| K8S 指标 | Doris | Node、Pod、Deployment、Service、事件 |
| MySQL 指标 | Doris | QPS、TPS、连接数、慢 SQL、锁等待 |
| Java 指标 | Doris | JVM、GC、Heap、线程、端口 |
| Doris 指标 | Doris | FE/BE 状态、查询、容量、Compaction |
| Flink 指标 | Doris | JobManager、TaskManager、Checkpoint、Backpressure |
| 告警事件 | Doris | 异常事件、风险事件、AI 分析结果 |
| 诊断快照 | 对象存储 | 大文本、日志片段、诊断上下文 |

## 6. 核心表结构设计

### Agent 注册表

```sql
CREATE TABLE aiops_agent (
    agent_id        VARCHAR(128),
    hostname        VARCHAR(255),
    ip              VARCHAR(64),
    os              VARCHAR(128),
    arch            VARCHAR(64),
    version         VARCHAR(64),
    status          VARCHAR(32),
    last_heartbeat  DATETIME,
    created_at      DATETIME,
    updated_at      DATETIME
)
UNIQUE KEY(agent_id)
DISTRIBUTED BY HASH(agent_id) BUCKETS 16;
```

### Linux 指标表

```sql
CREATE TABLE linux_metrics (
    ts              DATETIME,
    agent_id        VARCHAR(128),
    hostname        VARCHAR(255),
    ip              VARCHAR(64),
    cpu_usage       DOUBLE,
    load1           DOUBLE,
    load5           DOUBLE,
    load15          DOUBLE,
    mem_total       BIGINT,
    mem_used        BIGINT,
    mem_usage       DOUBLE,
    disk_total      BIGINT,
    disk_used       BIGINT,
    disk_usage      DOUBLE,
    net_rx_bytes    BIGINT,
    net_tx_bytes    BIGINT,
    process_count   INT,
    collected_at    DATETIME
)
DUPLICATE KEY(ts, agent_id)
PARTITION BY RANGE(ts) ()
DISTRIBUTED BY HASH(agent_id) BUCKETS 32;
```

### K8S Pod 指标表

```sql
CREATE TABLE k8s_pod_metrics (
    ts              DATETIME,
    cluster_id      VARCHAR(128),
    namespace       VARCHAR(128),
    pod_name        VARCHAR(255),
    node_name       VARCHAR(255),
    status          VARCHAR(64),
    restart_count   INT,
    cpu_request     DOUBLE,
    cpu_limit       DOUBLE,
    cpu_usage       DOUBLE,
    mem_request     BIGINT,
    mem_limit       BIGINT,
    mem_usage       BIGINT,
    created_at      DATETIME,
    collected_at    DATETIME
)
DUPLICATE KEY(ts, cluster_id, namespace, pod_name)
PARTITION BY RANGE(ts) ()
DISTRIBUTED BY HASH(cluster_id, namespace) BUCKETS 32;
```

### MySQL 指标表

```sql
CREATE TABLE mysql_metrics (
    ts                  DATETIME,
    instance_id         VARCHAR(128),
    host                VARCHAR(255),
    port                INT,
    qps                 DOUBLE,
    tps                 DOUBLE,
    connections         INT,
    max_connections     INT,
    threads_running     INT,
    slow_queries        BIGINT,
    lock_waits          BIGINT,
    buffer_pool_hit     DOUBLE,
    replication_delay   BIGINT,
    collected_at        DATETIME
)
DUPLICATE KEY(ts, instance_id)
PARTITION BY RANGE(ts) ()
DISTRIBUTED BY HASH(instance_id) BUCKETS 16;
```

### Java 进程指标表

```sql
CREATE TABLE java_process_metrics (
    ts              DATETIME,
    agent_id        VARCHAR(128),
    hostname        VARCHAR(255),
    pid             BIGINT,
    app_name        VARCHAR(255),
    jar_path        VARCHAR(1024),
    main_class      VARCHAR(512),
    jvm_args        STRING,
    gc_type         VARCHAR(128),
    heap_max        BIGINT,
    heap_used       BIGINT,
    thread_count    INT,
    ports           STRING,
    collected_at    DATETIME
)
DUPLICATE KEY(ts, agent_id, pid)
PARTITION BY RANGE(ts) ()
DISTRIBUTED BY HASH(agent_id) BUCKETS 32;
```

### 告警事件表

```sql
CREATE TABLE aiops_events (
    event_id        VARCHAR(128),
    ts              DATETIME,
    source_type     VARCHAR(64),
    source_id       VARCHAR(255),
    severity        VARCHAR(32),
    title           VARCHAR(255),
    message         STRING,
    labels          JSON,
    raw_data        JSON,
    status          VARCHAR(32),
    created_at      DATETIME
)
UNIQUE KEY(event_id)
PARTITION BY RANGE(ts) ()
DISTRIBUTED BY HASH(source_id) BUCKETS 32;
```

## 7. API 设计

### Agent 注册

```http
POST /api/v1/agents/register
```

```json
{
  "agent_id": "agent-001",
  "hostname": "node-01",
  "ip": "10.0.0.11",
  "os": "linux",
  "arch": "amd64",
  "version": "1.0.0"
}
```

### Agent 心跳

```http
POST /api/v1/agents/heartbeat
```

```json
{
  "agent_id": "agent-001",
  "timestamp": "2026-06-07T10:00:00+08:00",
  "version": "1.0.0",
  "plugins": [
    {
      "name": "linux",
      "version": "1.0.0",
      "status": "running"
    }
  ]
}
```

### 数据上报

```http
POST /api/v1/metrics/report
```

```json
{
  "agent_id": "agent-001",
  "timestamp": "2026-06-07T10:00:00+08:00",
  "batch_id": "batch-20260607100000",
  "metrics": [
    {
      "type": "linux",
      "name": "system_status",
      "timestamp": "2026-06-07T10:00:00+08:00",
      "data": {
        "cpu_usage": 32.5,
        "mem_usage": 71.2,
        "load1": 2.3
      }
    }
  ]
}
```

## 8. Agent 与 Server 通信协议

MVP 阶段优先使用 HTTPS JSON，后续可扩展 gRPC。

通信要求：

- 全链路 TLS
- Agent Token 认证
- 请求签名防篡改
- 批量上报
- gzip 压缩
- 失败重试
- 指数退避
- 幂等 batch_id
- 服务端限流
- Agent 本地缓存保护

## 9. 插件机制设计

```go
type CollectorPlugin interface {
    Name() string
    Version() string
    Init(ctx context.Context, config PluginConfig) error
    Collect(ctx context.Context) ([]Metric, error)
    Shutdown(ctx context.Context) error
}
```

插件类型：

- linux
- java
- k8s
- mysql
- doris
- redis
- flink
- seatunnel

插件能力：

- 支持启停
- 支持配置中心下发采集周期
- 支持版本升级
- 支持签名校验
- 支持失败隔离
- 支持资源限制
- 支持热加载或滚动重启加载

## 10. 高可用方案

Agent 端：

- 本地 Buffer Queue
- 上报失败自动重试
- 服务端多地址自动切换
- 采集插件异常隔离
- 单插件超时控制
- Agent 自身资源限制
- 热更新失败自动回滚

Server 端：

- Ingestion Server 多副本部署
- 无状态服务，支持负载均衡
- Doris 多 FE / 多 BE
- 配置中心高可用
- 插件仓库多副本
- API 服务限流和熔断

数据可靠性：

- batch_id 幂等写入
- Agent 本地短期缓存
- Server 批量写入失败重试
- Doris 分区副本
- 关键事件单独落库

## 11. 安全方案

| 安全项 | 设计 |
|---|---|
| 身份认证 | Agent 注册后获取 Token |
| 通信安全 | TLS / mTLS |
| 数据防篡改 | HMAC 请求签名 |
| 插件安全 | 插件包签名校验 |
| 权限控制 | 不同采集插件最小权限 |
| 配置安全 | 敏感配置加密存储 |
| 审计 | Agent 注册、配置变更、插件升级记录审计 |
| 网络隔离 | Server 端仅开放必要端口 |
| MySQL 采集 | 使用只读最小权限账号 |

## 12. 后续 AI 接入方案

AI 分析平台通过统一 Query API 查询 Doris 数据，MCP Tool 用于实时诊断。

AI 可支持的问题：

- 最近 7 天 CPU 最高的服务器有哪些？
- 哪些 Pod 最近频繁重启？
- 哪个 MySQL 实例存在慢 SQL 风险？
- 哪个 Doris BE 节点容量增长最快？
- 订单系统为什么变慢？
- 未来 30 天哪些服务器磁盘可能打满？

AI Gateway 职责：

- 自然语言转查询
- 查询 Doris 指标数据
- 查询事件和告警
- 调用 MCP 实时诊断工具
- 生成根因分析报告
- 生成容量预测报告
- 生成处置建议

MCP Tool 示例：

```json
{
  "name": "query_linux_metrics",
  "description": "查询 Linux 主机运行指标",
  "input_schema": {
    "type": "object",
    "properties": {
      "host": {
        "type": "string"
      },
      "start_time": {
        "type": "string"
      },
      "end_time": {
        "type": "string"
      },
      "metric": {
        "type": "string",
        "enum": ["cpu", "memory", "disk", "load", "network"]
      }
    },
    "required": ["start_time", "end_time", "metric"]
  }
}
```

## 13. MVP 落地顺序

第一版：

1. Agent Core
2. Linux Collector
3. Java Process Collector
4. HTTP 上报
5. Heartbeat
6. Doris Linux 指标表
7. 简单 Query API
8. AI Gateway 查询接口

第二版：

1. Kubernetes Collector
2. MySQL Collector
3. Doris Collector
4. Redis Collector
5. Flink Collector
6. SeaTunnel Collector
7. MCP Tool
8. AI 根因分析和容量预测

## 14. 架构约束

- Agent 使用 Go 开发。
- 单 Agent 内存占用目标小于 50MB。
- 单 Agent CPU 占用目标小于 1%。
- 支持插件机制。
- 支持热更新。
- 支持配置中心。
- 支持 TLS 通信。
- 支持批量部署。
- MVP 数据链路保持轻量，不引入 Kafka / Pulsar。
- MVP 不引入 Flink / Aggregator 清洗链路。
- Flink 作为采集对象，不作为采集链路中的处理组件。
