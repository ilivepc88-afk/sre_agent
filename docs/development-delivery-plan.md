# AIOps Agent 全阶段开发交付计划

> 本计划基于当前架构基线：MVP 不引入 Kafka / Pulsar，不引入 Flink / Aggregator 清洗链路。Agent 直接上报到 Ingestion Server，Server 写入 Doris / ClickHouse 或提供查询 API。

## 阶段 1：总体架构设计

目标：

- 明确 Agent、Server、存储、AI Gateway、MCP 的整体边界。
- 明确采集对象：Linux、Java、Kubernetes、MySQL、Doris、Redis、Flink、SeaTunnel。
- 明确 MVP 链路：Agent -> Ingestion Server -> Doris / ClickHouse -> AI Gateway -> MCP。

交付物：

- 架构设计文档：[architecture-phase1.md](architecture-phase1.md)
- 数据流设计
- 模块划分
- API 草案
- 插件机制设计
- 高可用和安全方案

验收标准：

- 后续所有开发均可基于该文档扩展。
- 架构文档中明确不依赖 Kafka / Pulsar 和 Flink / Aggregator 清洗链路。

## 阶段 2：MVP Agent 与 Server 主链路

目标：

- 交付可以部署到 Linux 服务器的 Go MVP。
- 支持 Linux 指标采集、Java 进程识别、HTTP 上报、心跳。
- Server 支持注册、心跳、指标接收、简单查询、AI Gateway 查询接口。
- 提供 Doris Linux 指标建表 SQL。

交付范围：

- Agent Core
- Linux Collector
- Java Process Collector
- HTTP Reporter
- Heartbeat
- Prometheus 风格 Agent 自监控指标
- Ingestion Server
- Query API
- AI Gateway Query API
- Doris Linux 指标 SQL
- 配置样例和 HTTP 测试文档

验收标准：

- 在 Linux 服务器执行 `go build ./cmd/agent` 和 `go build ./cmd/server` 成功。
- 启动 Server 后，`/healthz` 返回正常。
- 启动 Agent 后，Server 可以收到心跳和指标。
- 可以通过 HTTP 查询最新 Linux 指标和 CPU Top 主机。
- 可以通过 AI Gateway 查询接口模拟“最近 CPU 最高服务器”类问题。

## 阶段 3：Linux Collector 增强

目标：

- 完整覆盖 Linux 主机资产、CPU、内存、Load、磁盘、网络、进程、端口、服务、Docker。
- 支持增量采集。
- 支持大规模进程场景优化。

交付范围：

- `/proc/stat`
- `/proc/meminfo`
- `/proc/loadavg`
- `/proc/net/dev`
- `/proc/*`
- `/proc/mounts` + `statfs`
- 端口监听识别
- systemd 服务采集
- Docker 容器识别
- 进程采样和 TopN 策略

验收标准：

- 单次采集耗时可控。
- 默认进程采样不会导致百万级进程场景内存爆炸。
- 输出统一 JSON。

## 阶段 4：Java Process Collector 增强

目标：

- 自动识别企业常见 Java 应用。
- 支持 Spring Boot、Tomcat、Doris FE/BE、Flink、Kafka、Nacos、Sentinel、RocketMQ。

交付范围：

- `/proc/PID/cmdline`
- jps / jcmd 可选增强
- JVM 参数解析
- Jar 包识别
- GC 类型识别
- Heap 参数识别
- 线程数
- 监听端口

验收标准：

- 能识别主要 Java 应用类型。
- 低权限环境下仍可基于 `/proc` 获取基础信息。

## 阶段 5：Kubernetes Collector

目标：

- 通过 InClusterConfig 连接 Kubernetes API。
- 支持 10000+ Pod 集群。

交付范围：

- Node
- Namespace
- Deployment
- StatefulSet
- DaemonSet
- Pod
- Service
- Ingress
- PVC / PV
- 事件采集
- Pod 重启次数、资源请求、资源限制
- Metrics API CPU / Memory 使用率
- 分页查询和本地缓存

验收标准：

- 大集群分页采集稳定。
- 采集周期可配置。
- API Server 压力可控。

## 阶段 6：MySQL Collector

目标：

- 支持 MySQL 5.7 / 8.0、RDS、多实例。
- 使用最小权限账号采集关键指标。

交付范围：

- `SHOW GLOBAL STATUS`
- `SHOW PROCESSLIST`
- `information_schema`
- `performance_schema`
- QPS / TPS
- 连接数
- 慢 SQL
- 锁等待
- Buffer Pool 命中率
- 主从延迟
- Binlog 状态

验收标准：

- 支持连接池。
- 单实例异常不影响其他实例。
- 最小权限账号可运行。

## 阶段 7：Doris 数据仓库

目标：

- 设计面向 AI 分析的 Doris ODS / DWD / ADS 模型。
- 支持 1000 台服务器、1 分钟采集一次、保留 2 年。

交付范围：

- Linux 指标表
- Java 指标表
- K8S 指标表
- MySQL 指标表
- Doris 指标表
- 告警事件表
- ODS / DWD / ADS
- 分区策略
- 分桶策略
- 物化视图
- Rollup
- 冷热分层

验收标准：

- 支持常见 AI 运维分析查询。
- 支持容量趋势和异常检测。

## 阶段 8：AI 运维分析与 MCP

目标：

- 提供 AI Gateway 和 MCP Tool。
- 支持自然语言运维分析。

交付范围：

- REST API
- MCP Tool 定义
- Function Calling Schema
- OpenAPI
- 查询模板
- 根因分析报告结构
- 容量预测接口

验收标准：

- AI 能回答 CPU Top、Pod 重启、MySQL 慢 SQL 风险、Doris 容量增长、未来容量预测等问题。
- MCP Tool 可执行实时诊断查询。

## 阶段 9：生产化能力

目标：

- 支持批量部署、热更新、插件签名、安全审计、高可用。

交付范围：

- systemd 部署
- Kubernetes DaemonSet 部署
- Agent 自动注册
- 插件仓库
- 配置中心
- TLS / mTLS
- HMAC 请求签名
- 本地缓存
- 失败重试
- 限流熔断
- 版本回滚

验收标准：

- 可在 100~1000 台服务器批量部署。
- 单 Agent 内存目标小于 50MB。
- 单 Agent CPU 目标小于 1%。
- 上报链路故障后可恢复。

