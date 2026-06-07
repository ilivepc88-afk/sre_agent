package linux

import (
	"bufio"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"sre_agent/internal/common"
	"sre_agent/internal/config"
)

type Collector struct {
	procRoot           string
	processSampleLimit int
	prevCPU            cpuStat
	hasPrevCPU         bool
}

type cpuStat struct {
	idle  uint64
	total uint64
}

func New() *Collector {
	return &Collector{procRoot: "/proc", processSampleLimit: 20}
}

func (c *Collector) Name() string { return "linux" }

func (c *Collector) Version() string { return "0.1.0" }

func (c *Collector) Init(ctx context.Context, cfg config.CollectorConfig) error {
	if cfg.ProcessSampleLimit > 0 {
		c.processSampleLimit = cfg.ProcessSampleLimit
	}
	return nil
}

func (c *Collector) Shutdown(ctx context.Context) error { return nil }

func (c *Collector) Collect(ctx context.Context) ([]common.Metric, error) {
	if runtime.GOOS != "linux" {
		return nil, errors.New("linux collector only supports linux")
	}

	host, _ := os.Hostname()
	now := time.Now()
	cpu, _ := c.readCPU()
	mem, _ := c.readMemInfo()
	load, _ := c.readLoad()
	disks, diskSummary := c.readDisk()
	netDev, netSummary := c.readNetwork()
	processes, processCount := c.readProcesses(ctx)
	hostInfo := c.readHostInfo()

	data := map[string]any{
		"host":          host,
		"timestamp":     now,
		"host_info":     hostInfo,
		"cpu":           cpu,
		"memory":        mem,
		"load":          load,
		"disk":          diskSummary,
		"disks":         disks,
		"network":       netSummary,
		"network_devs":  netDev,
		"process_count": processCount,
		"processes":     processes,
	}

	return []common.Metric{{
		Type:      "linux",
		Name:      "system_status",
		Timestamp: now,
		Data:      data,
	}}, nil
}

func (c *Collector) readHostInfo() map[string]any {
	info := map[string]any{
		"os":     readFirstExisting("/etc/os-release", c.procRoot+"/version"),
		"kernel": strings.TrimSpace(readFile(c.procRoot + "/version")),
	}
	if cpuinfo := readFile(c.procRoot + "/cpuinfo"); cpuinfo != "" {
		model := ""
		cores := 0
		scanner := bufio.NewScanner(strings.NewReader(cpuinfo))
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "model name") && model == "" {
				parts := strings.SplitN(line, ":", 2)
				if len(parts) == 2 {
					model = strings.TrimSpace(parts[1])
				}
			}
			if strings.HasPrefix(line, "processor") {
				cores++
			}
		}
		info["cpu_model"] = model
		info["cpu_cores"] = cores
	}
	return info
}

func (c *Collector) readCPU() (map[string]any, error) {
	file, err := os.Open(c.procRoot + "/stat")
	if err != nil {
		return nil, err
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	if !scanner.Scan() {
		return nil, scanner.Err()
	}
	fields := strings.Fields(scanner.Text())
	if len(fields) < 8 || fields[0] != "cpu" {
		return nil, errors.New("invalid /proc/stat cpu line")
	}
	var values []uint64
	for _, raw := range fields[1:] {
		v, _ := strconv.ParseUint(raw, 10, 64)
		values = append(values, v)
	}
	idle := values[3]
	if len(values) > 4 {
		idle += values[4]
	}
	var total uint64
	for _, v := range values {
		total += v
	}
	stat := cpuStat{idle: idle, total: total}
	usage := 0.0
	if c.hasPrevCPU {
		totalDelta := stat.total - c.prevCPU.total
		idleDelta := stat.idle - c.prevCPU.idle
		if totalDelta > 0 {
			usage = float64(totalDelta-idleDelta) * 100 / float64(totalDelta)
		}
	}
	c.prevCPU = stat
	c.hasPrevCPU = true
	return map[string]any{"usage_percent": usage, "idle_jiffies": idle, "total_jiffies": total}, nil
}

func (c *Collector) readMemInfo() (map[string]any, error) {
	file, err := os.Open(c.procRoot + "/meminfo")
	if err != nil {
		return nil, err
	}
	defer file.Close()

	values := map[string]uint64{}
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		parts := strings.Fields(scanner.Text())
		if len(parts) < 2 {
			continue
		}
		key := strings.TrimSuffix(parts[0], ":")
		value, _ := strconv.ParseUint(parts[1], 10, 64)
		values[key] = value * 1024
	}
	total := values["MemTotal"]
	available := values["MemAvailable"]
	used := uint64(0)
	usage := 0.0
	if total > available {
		used = total - available
		usage = float64(used) * 100 / float64(total)
	}
	return map[string]any{
		"total_bytes":     total,
		"available_bytes": available,
		"used_bytes":      used,
		"usage_percent":   usage,
	}, scanner.Err()
}

func (c *Collector) readLoad() (map[string]any, error) {
	raw := strings.Fields(readFile(c.procRoot + "/loadavg"))
	if len(raw) < 3 {
		return nil, errors.New("invalid loadavg")
	}
	load1, _ := strconv.ParseFloat(raw[0], 64)
	load5, _ := strconv.ParseFloat(raw[1], 64)
	load15, _ := strconv.ParseFloat(raw[2], 64)
	return map[string]any{"load1": load1, "load5": load5, "load15": load15}, nil
}

func (c *Collector) readDisk() ([]map[string]any, map[string]any) {
	file, err := os.Open(c.procRoot + "/mounts")
	if err != nil {
		return nil, map[string]any{}
	}
	defer file.Close()

	var disks []map[string]any
	var total, used uint64
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 3 {
			continue
		}
		device, mountPoint, fsType := fields[0], fields[1], fields[2]
		if shouldSkipFS(fsType, device) {
			continue
		}
		var stat syscall.Statfs_t
		if err := syscall.Statfs(mountPoint, &stat); err != nil {
			continue
		}
		size := stat.Blocks * uint64(stat.Bsize)
		free := stat.Bavail * uint64(stat.Bsize)
		diskUsed := uint64(0)
		usage := 0.0
		if size > free {
			diskUsed = size - free
			usage = float64(diskUsed) * 100 / float64(size)
		}
		total += size
		used += diskUsed
		disks = append(disks, map[string]any{
			"device":        device,
			"mount":         mountPoint,
			"fstype":        fsType,
			"total_bytes":   size,
			"used_bytes":    diskUsed,
			"usage_percent": usage,
		})
	}
	usage := 0.0
	if total > 0 {
		usage = float64(used) * 100 / float64(total)
	}
	return disks, map[string]any{"total_bytes": total, "used_bytes": used, "usage_percent": usage}
}

func (c *Collector) readNetwork() ([]map[string]any, map[string]any) {
	file, err := os.Open(c.procRoot + "/net/dev")
	if err != nil {
		return nil, map[string]any{}
	}
	defer file.Close()

	var devices []map[string]any
	var rxTotal, txTotal uint64
	scanner := bufio.NewScanner(file)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		if lineNo <= 2 {
			continue
		}
		parts := strings.Split(scanner.Text(), ":")
		if len(parts) != 2 {
			continue
		}
		name := strings.TrimSpace(parts[0])
		fields := strings.Fields(parts[1])
		if len(fields) < 16 {
			continue
		}
		rx, _ := strconv.ParseUint(fields[0], 10, 64)
		tx, _ := strconv.ParseUint(fields[8], 10, 64)
		rxTotal += rx
		txTotal += tx
		devices = append(devices, map[string]any{"name": name, "rx_bytes": rx, "tx_bytes": tx})
	}
	return devices, map[string]any{"rx_bytes": rxTotal, "tx_bytes": txTotal}
}

func (c *Collector) readProcesses(ctx context.Context) ([]map[string]any, int) {
	entries, err := os.ReadDir(c.procRoot)
	if err != nil {
		return nil, 0
	}
	limit := c.processSampleLimit
	top := make([]map[string]any, 0, limit)
	count := 0
	for _, entry := range entries {
		select {
		case <-ctx.Done():
			return top, count
		default:
		}
		if !entry.IsDir() || !isNumeric(entry.Name()) {
			continue
		}
		count++
		if limit <= 0 {
			continue
		}
		pid := entry.Name()
		status := parseStatus(c.procRoot + "/" + pid + "/status")
		rss := uint64FromAny(status["rss_bytes"])
		cmdline := strings.ReplaceAll(readFile(c.procRoot+"/"+pid+"/cmdline"), "\x00", " ")
		proc := map[string]any{
			"pid":       pid,
			"name":      status["name"],
			"state":     status["state"],
			"rss_bytes": rss,
			"cmdline":   strings.TrimSpace(cmdline),
		}
		top = appendTopRSS(top, proc, limit)
	}
	sort.Slice(top, func(i, j int) bool {
		return uint64FromAny(top[i]["rss_bytes"]) > uint64FromAny(top[j]["rss_bytes"])
	})
	return top, count
}

func appendTopRSS(items []map[string]any, item map[string]any, limit int) []map[string]any {
	if len(items) < limit {
		return append(items, item)
	}
	minIndex := 0
	minRSS := uint64FromAny(items[0]["rss_bytes"])
	for i := 1; i < len(items); i++ {
		rss := uint64FromAny(items[i]["rss_bytes"])
		if rss < minRSS {
			minRSS = rss
			minIndex = i
		}
	}
	if uint64FromAny(item["rss_bytes"]) > minRSS {
		items[minIndex] = item
	}
	return items
}

func parseStatus(path string) map[string]any {
	result := map[string]any{}
	file, err := os.Open(path)
	if err != nil {
		return result
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := scanner.Text()
		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			continue
		}
		key := strings.TrimSpace(parts[0])
		val := strings.TrimSpace(parts[1])
		switch key {
		case "Name":
			result["name"] = val
		case "State":
			result["state"] = val
		case "VmRSS":
			fields := strings.Fields(val)
			if len(fields) > 0 {
				kb, _ := strconv.ParseUint(fields[0], 10, 64)
				result["rss_bytes"] = kb * 1024
			}
		}
	}
	return result
}

func shouldSkipFS(fsType, device string) bool {
	if strings.HasPrefix(device, "overlay") {
		return true
	}
	switch fsType {
	case "proc", "sysfs", "devtmpfs", "devpts", "tmpfs", "cgroup", "cgroup2", "pstore", "securityfs", "debugfs", "tracefs", "fusectl", "mqueue", "hugetlbfs", "configfs", "nsfs", "squashfs", "overlay":
		return true
	default:
		return false
	}
}

func readFirstExisting(paths ...string) string {
	for _, path := range paths {
		if raw := readFile(path); raw != "" {
			return strings.TrimSpace(raw)
		}
	}
	return ""
}

func readFile(path string) string {
	raw, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return ""
	}
	return string(raw)
}

func isNumeric(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func uint64FromAny(v any) uint64 {
	switch t := v.(type) {
	case uint64:
		return t
	case int:
		return uint64(t)
	default:
		return 0
	}
}
