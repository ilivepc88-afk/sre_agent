-- Doris Linux 指标 MVP 表结构
-- 适用链路：Agent -> Ingestion Server -> Doris

CREATE DATABASE IF NOT EXISTS aiops;

USE aiops;

CREATE TABLE IF NOT EXISTS linux_metrics (
    ts              DATETIME NOT NULL COMMENT '采集时间',
    agent_id        VARCHAR(128) NOT NULL COMMENT 'Agent ID',
    hostname        VARCHAR(255) COMMENT '主机名',
    ip              VARCHAR(64) COMMENT '主机 IP',

    cpu_usage       DOUBLE COMMENT 'CPU 使用率',
    load1           DOUBLE COMMENT '1 分钟 Load',
    load5           DOUBLE COMMENT '5 分钟 Load',
    load15          DOUBLE COMMENT '15 分钟 Load',

    mem_total       BIGINT COMMENT '内存总量 bytes',
    mem_used        BIGINT COMMENT '内存已用 bytes',
    mem_usage       DOUBLE COMMENT '内存使用率',

    disk_total      BIGINT COMMENT '磁盘总量 bytes',
    disk_used       BIGINT COMMENT '磁盘已用 bytes',
    disk_usage      DOUBLE COMMENT '磁盘使用率',

    net_rx_bytes    BIGINT COMMENT '网卡接收总 bytes',
    net_tx_bytes    BIGINT COMMENT '网卡发送总 bytes',

    process_count   INT COMMENT '进程数量',
    raw_json        JSON COMMENT '原始采集 JSON',
    collected_at    DATETIME COMMENT 'Server 接收时间'
)
DUPLICATE KEY(ts, agent_id)
PARTITION BY RANGE(ts) ()
DISTRIBUTED BY HASH(agent_id) BUCKETS 32
PROPERTIES (
    "replication_num" = "3",
    "dynamic_partition.enable" = "true",
    "dynamic_partition.time_unit" = "DAY",
    "dynamic_partition.start" = "-730",
    "dynamic_partition.end" = "7",
    "dynamic_partition.prefix" = "p",
    "dynamic_partition.buckets" = "32"
);

CREATE MATERIALIZED VIEW IF NOT EXISTS linux_metrics_5m_mv
DISTRIBUTED BY HASH(agent_id) BUCKETS 32
AS
SELECT
    date_trunc(ts, 'minute') AS minute_ts,
    agent_id,
    hostname,
    MAX(cpu_usage) AS max_cpu_usage,
    AVG(cpu_usage) AS avg_cpu_usage,
    MAX(mem_usage) AS max_mem_usage,
    AVG(mem_usage) AS avg_mem_usage,
    MAX(disk_usage) AS max_disk_usage,
    AVG(disk_usage) AS avg_disk_usage
FROM linux_metrics
GROUP BY date_trunc(ts, 'minute'), agent_id, hostname;

