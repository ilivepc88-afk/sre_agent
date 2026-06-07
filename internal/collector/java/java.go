package java

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"sre_agent/internal/common"
	"sre_agent/internal/config"
)

type Collector struct {
	procRoot           string
	processSampleLimit int
}

func New() *Collector {
	return &Collector{procRoot: "/proc", processSampleLimit: 200}
}

func (c *Collector) Name() string { return "java" }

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
		return nil, nil
	}

	portsByPID := c.listenPortsByPID()
	entries, err := os.ReadDir(c.procRoot)
	if err != nil {
		return nil, err
	}

	processes := make([]map[string]any, 0)
	for _, entry := range entries {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}
		if len(processes) >= c.processSampleLimit {
			break
		}
		if !entry.IsDir() || !isNumeric(entry.Name()) {
			continue
		}
		pid, _ := strconv.Atoi(entry.Name())
		cmdline := readCmdline(filepath.Join(c.procRoot, entry.Name(), "cmdline"))
		if !looksLikeJava(cmdline) {
			continue
		}
		args := strings.Fields(cmdline)
		proc := analyzeJavaProcess(pid, args)
		proc["thread_count"] = readThreadCount(filepath.Join(c.procRoot, entry.Name(), "status"))
		proc["ports"] = portsByPID[pid]
		processes = append(processes, proc)
	}

	sort.Slice(processes, func(i, j int) bool {
		return intFromAny(processes[i]["pid"]) < intFromAny(processes[j]["pid"])
	})

	now := time.Now()
	return []common.Metric{{
		Type:      "java",
		Name:      "processes",
		Timestamp: now,
		Data: map[string]any{
			"timestamp": now,
			"count":     len(processes),
			"processes": processes,
		},
	}}, nil
}

func analyzeJavaProcess(pid int, args []string) map[string]any {
	result := map[string]any{
		"pid":        pid,
		"app_name":   "",
		"jar":        "",
		"main_class": "",
		"jvm_args":   []string{},
		"gc_type":    "",
		"heap":       map[string]any{},
	}

	var jvmArgs []string
	for i, arg := range args {
		if strings.HasPrefix(arg, "-X") || strings.HasPrefix(arg, "-D") || strings.HasPrefix(arg, "-XX:") {
			jvmArgs = append(jvmArgs, arg)
		}
		if arg == "-jar" && i+1 < len(args) {
			jar := args[i+1]
			result["jar"] = jar
			result["app_name"] = appNameFromJar(jar)
		}
		if !strings.HasPrefix(arg, "-") && strings.Contains(arg, ".") && result["main_class"] == "" && !strings.HasSuffix(arg, ".jar") {
			result["main_class"] = arg
			if result["app_name"] == "" {
				result["app_name"] = appNameFromClass(arg)
			}
		}
	}
	result["jvm_args"] = jvmArgs
	result["gc_type"] = detectGC(jvmArgs)
	result["heap"] = parseHeap(jvmArgs)
	result["app_type"] = detectAppType(args)
	if result["app_name"] == "" {
		result["app_name"] = result["app_type"]
	}
	return result
}

func detectGC(args []string) string {
	for _, arg := range args {
		switch {
		case strings.Contains(arg, "UseG1GC"):
			return "G1GC"
		case strings.Contains(arg, "UseZGC"):
			return "ZGC"
		case strings.Contains(arg, "UseShenandoahGC"):
			return "ShenandoahGC"
		case strings.Contains(arg, "UseConcMarkSweepGC"):
			return "CMS"
		case strings.Contains(arg, "UseParallelGC"):
			return "ParallelGC"
		}
	}
	return "unknown"
}

func parseHeap(args []string) map[string]any {
	heap := map[string]any{}
	for _, arg := range args {
		if strings.HasPrefix(arg, "-Xms") {
			heap["xms"] = strings.TrimPrefix(arg, "-Xms")
		}
		if strings.HasPrefix(arg, "-Xmx") {
			heap["xmx"] = strings.TrimPrefix(arg, "-Xmx")
		}
		if strings.HasPrefix(arg, "-XX:MaxRAMPercentage=") {
			heap["max_ram_percentage"] = strings.TrimPrefix(arg, "-XX:MaxRAMPercentage=")
		}
	}
	return heap
}

func detectAppType(args []string) string {
	joined := strings.ToLower(strings.Join(args, " "))
	switch {
	case strings.Contains(joined, "springframework.boot") || strings.Contains(joined, "spring-boot"):
		return "springboot"
	case strings.Contains(joined, "catalina") || strings.Contains(joined, "tomcat"):
		return "tomcat"
	case strings.Contains(joined, "doris"):
		return "doris"
	case strings.Contains(joined, "flink"):
		if strings.Contains(joined, "taskmanager") {
			return "flink-taskmanager"
		}
		if strings.Contains(joined, "jobmanager") {
			return "flink-jobmanager"
		}
		return "flink"
	case strings.Contains(joined, "kafka"):
		return "kafka"
	case strings.Contains(joined, "nacos"):
		return "nacos"
	case strings.Contains(joined, "sentinel"):
		return "sentinel"
	case strings.Contains(joined, "rocketmq"):
		return "rocketmq"
	default:
		return "java"
	}
}

func (c *Collector) listenPortsByPID() map[int][]int {
	inodes := map[string]int{}
	for _, table := range []string{"net/tcp", "net/tcp6"} {
		for inode, port := range readListenInodes(filepath.Join(c.procRoot, table)) {
			inodes[inode] = port
		}
	}
	if len(inodes) == 0 {
		return map[int][]int{}
	}

	result := map[int][]int{}
	entries, err := os.ReadDir(c.procRoot)
	if err != nil {
		return result
	}
	for _, entry := range entries {
		if !entry.IsDir() || !isNumeric(entry.Name()) {
			continue
		}
		pid, _ := strconv.Atoi(entry.Name())
		fdDir := filepath.Join(c.procRoot, entry.Name(), "fd")
		fds, err := os.ReadDir(fdDir)
		if err != nil {
			continue
		}
		for _, fd := range fds {
			target, err := os.Readlink(filepath.Join(fdDir, fd.Name()))
			if err != nil {
				continue
			}
			if !strings.HasPrefix(target, "socket:[") {
				continue
			}
			inode := strings.TrimSuffix(strings.TrimPrefix(target, "socket:["), "]")
			if port, ok := inodes[inode]; ok {
				result[pid] = append(result[pid], port)
			}
		}
	}
	for pid := range result {
		sort.Ints(result[pid])
		result[pid] = uniqueInts(result[pid])
	}
	return result
}

func readListenInodes(path string) map[string]int {
	result := map[string]int{}
	file, err := os.Open(path)
	if err != nil {
		return result
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		if lineNo == 1 {
			continue
		}
		fields := strings.Fields(scanner.Text())
		if len(fields) < 10 || fields[3] != "0A" {
			continue
		}
		local := fields[1]
		localParts := strings.Split(local, ":")
		if len(localParts) != 2 {
			continue
		}
		port64, err := strconv.ParseInt(localParts[1], 16, 32)
		if err != nil {
			continue
		}
		inode := fields[9]
		result[inode] = int(port64)
	}
	return result
}

func readCmdline(path string) string {
	raw, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(strings.ReplaceAll(string(raw), "\x00", " "))
}

func looksLikeJava(cmdline string) bool {
	lower := strings.ToLower(cmdline)
	return strings.Contains(lower, "java") || strings.Contains(lower, "org.apache.flink") || strings.Contains(lower, "kafka.kafka")
}

func readThreadCount(path string) int {
	file, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "Threads:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 2 {
			v, _ := strconv.Atoi(fields[1])
			return v
		}
	}
	return 0
}

func appNameFromJar(jar string) string {
	base := filepath.Base(jar)
	base = strings.TrimSuffix(base, ".jar")
	return base
}

func appNameFromClass(class string) string {
	parts := strings.Split(class, ".")
	if len(parts) == 0 {
		return class
	}
	return parts[len(parts)-1]
}

func uniqueInts(items []int) []int {
	if len(items) == 0 {
		return items
	}
	out := items[:1]
	for _, item := range items[1:] {
		if item != out[len(out)-1] {
			out = append(out, item)
		}
	}
	return out
}

func isNumeric(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

func intFromAny(v any) int {
	i, _ := v.(int)
	return i
}
