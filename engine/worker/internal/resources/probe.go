package resources

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// cgroup v1 reports no limit as a page-rounded max int64.
const unlimitedMemory = int64(1) << 60

type reading struct {
	// cpuBusy: CPU seconds (container), or busy jiffies × CPUs (VM) so that its ratio to cpuTotal is in cores.
	cpuBusy float64
	// cpuTotal is the total jiffies in VM mode, unused in container mode where wall time is the reference.
	cpuTotal float64
	// memCurrent is the working set: memory used without the reclaimable page cache.
	memCurrent int64
	memLimit   int64
	oomKills   int64
	// limitOOMs counts the cgroups of a VM reaching their own memory limit, see job-resource-report.md §1.3.
	limitOOMs int64
	// Total "some" stall times from PSI, in seconds.
	cpuStall float64
	memStall float64
}

type mode int

const (
	modeVM mode = iota
	modeContainer
)

func (m mode) String() string {
	if m == modeContainer {
		return "container"
	}
	return "vm"
}

type probe struct {
	root     string
	mode     mode
	cgroupV2 bool
	// cgroup directories, empty when not found.
	memDir string
	cpuDir string
}

func newProbe(root string, getenv func(string) string) *probe {
	p := &probe{root: root}
	p.resolveCgroup()

	switch {
	case fileExists(p.path("/.dockerenv")), fileExists(p.path("/run/.containerenv")), getenv("KUBERNETES_SERVICE_HOST") != "":
		p.mode = modeContainer
	case p.memDir != "" && p.cgroupMemoryLimit() > 0:
		p.mode = modeContainer
	default:
		p.mode = modeVM
	}
	return p
}

func (p *probe) path(elem ...string) string {
	return filepath.Join(append([]string{p.root}, elem...)...)
}

func (p *probe) resolveCgroup() {
	paths := parseProcCgroup(readFile(p.path("/proc/self/cgroup")))
	mount := p.path("/sys/fs/cgroup")

	if fileExists(filepath.Join(mount, "cgroup.controllers")) {
		p.cgroupV2 = true
		candidates := []string{filepath.Join(mount, paths[""].path), mount}
		p.memDir = cgroupDir(candidates, "memory.current")
		p.cpuDir = cgroupDir(candidates, "cpu.stat")
		return
	}

	memMount := filepath.Join(mount, "memory")
	p.memDir = cgroupDir([]string{filepath.Join(memMount, paths["memory"].path), memMount}, "memory.usage_in_bytes")

	var cpuCandidates []string
	for _, name := range []string{paths["cpuacct"].controllers, "cpuacct", "cpu,cpuacct", "cpuacct,cpu"} {
		if name == "" {
			continue
		}
		cpuMount := filepath.Join(mount, name)
		cpuCandidates = append(cpuCandidates, filepath.Join(cpuMount, paths["cpuacct"].path), cpuMount)
	}
	p.cpuDir = cgroupDir(cpuCandidates, "cpuacct.usage")
}

// Without a cgroup namespace, /proc/self/cgroup gives the host path while the container sees its cgroup at the mount root.
func cgroupDir(candidates []string, file string) string {
	for _, c := range candidates {
		if fileExists(filepath.Join(c, file)) {
			return c
		}
	}
	return ""
}

type cgroupEntry struct {
	// controllers is the controller list of the hierarchy, as in "cpu,cpuacct".
	controllers string
	path        string
}

// parseProcCgroup maps each controller of /proc/self/cgroup to its entry, "" being the cgroup v2 one.
func parseProcCgroup(data []byte) map[string]cgroupEntry {
	paths := map[string]cgroupEntry{}
	for _, line := range strings.Split(string(data), "\n") {
		parts := strings.SplitN(strings.TrimSpace(line), ":", 3)
		if len(parts) != 3 {
			continue
		}
		entry := cgroupEntry{controllers: parts[1], path: parts[2]}
		if parts[1] == "" {
			paths[""] = entry
			continue
		}
		for _, c := range strings.Split(parts[1], ",") {
			paths[c] = entry
		}
	}
	return paths
}

func (p *probe) read() reading {
	if p.mode == modeContainer {
		return p.readContainer()
	}
	return p.readVM()
}

func (p *probe) readVM() reading {
	var r reading
	busy, total, ncpu := parseProcStat(readFile(p.path("/proc/stat")))
	r.cpuBusy = busy * float64(ncpu)
	r.cpuTotal = total

	meminfo := parseKeyValues(readFile(p.path("/proc/meminfo")))
	memTotal := meminfo["MemTotal:"] * 1024
	if avail, ok := meminfo["MemAvailable:"]; ok && memTotal > 0 {
		r.memCurrent = memTotal - avail*1024
	}
	r.memLimit = memTotal
	r.oomKills = parseKeyValues(readFile(p.path("/proc/vmstat")))["oom_kill"]
	// Read after the kills: a cgroup counts its OOM before the kill it leads to.
	r.limitOOMs = p.cgroupLimitOOMs()
	r.cpuStall = parsePressureSome(readFile(p.path("/proc/pressure/cpu")))
	r.memStall = parsePressureSome(readFile(p.path("/proc/pressure/memory")))
	return r
}

// memory.events are hierarchical: the top-level cgroups hold the OOMs of the whole machine. Never raised for an OOM
// of the machine itself, which has no memory.events at the root.
func (p *probe) cgroupLimitOOMs() int64 {
	if !p.cgroupV2 {
		return 0
	}
	entries, err := os.ReadDir(p.path("/sys/fs/cgroup"))
	if err != nil {
		return 0
	}
	var n int64
	for _, e := range entries {
		if e.IsDir() {
			n += parseKeyValues(readFile(p.path("/sys/fs/cgroup", e.Name(), "memory.events")))["oom"]
		}
	}
	return n
}

func (p *probe) readContainer() reading {
	var r reading
	if p.cgroupV2 {
		if p.cpuDir != "" {
			r.cpuBusy = float64(parseKeyValues(readFile(filepath.Join(p.cpuDir, "cpu.stat")))["usage_usec"]) / 1e6
			r.cpuStall = parsePressureSome(readFile(filepath.Join(p.cpuDir, "cpu.pressure")))
		}
		if p.memDir != "" {
			r.memCurrent = workingSet(p.memDir, "memory.current", "inactive_file")
			r.oomKills = parseKeyValues(readFile(filepath.Join(p.memDir, "memory.events")))["oom_kill"]
			r.memStall = parsePressureSome(readFile(filepath.Join(p.memDir, "memory.pressure")))
		}
	} else {
		if p.cpuDir != "" {
			r.cpuBusy = float64(parseInt(readFile(filepath.Join(p.cpuDir, "cpuacct.usage")))) / 1e9
		}
		if p.memDir != "" {
			r.memCurrent = workingSet(p.memDir, "memory.usage_in_bytes", "total_inactive_file")
			r.oomKills = parseKeyValues(readFile(filepath.Join(p.memDir, "memory.oom_control")))["oom_kill"]
		}
	}
	r.memLimit = p.cgroupMemoryLimit()
	return r
}

// workingSet leaves out the inactive page cache; the kernel peak counters include it, so they are not used.
func workingSet(dir, usageFile, inactiveKey string) int64 {
	usage := parseInt(readFile(filepath.Join(dir, usageFile)))
	inactive := parseKeyValues(readFile(filepath.Join(dir, "memory.stat")))[inactiveKey]
	return max(0, usage-inactive)
}

// A cgroup limit above the memory of the machine is no real limit.
func (p *probe) cgroupMemoryLimit() int64 {
	if p.memDir == "" {
		return 0
	}
	var limit int64
	if p.cgroupV2 {
		limit = parseInt(readFile(filepath.Join(p.memDir, "memory.max")))
	} else {
		limit = parseInt(readFile(filepath.Join(p.memDir, "memory.limit_in_bytes")))
	}
	if limit <= 0 || limit >= unlimitedMemory {
		return 0
	}
	if memTotal := parseKeyValues(readFile(p.path("/proc/meminfo")))["MemTotal:"] * 1024; memTotal > 0 && limit > memTotal {
		return 0
	}
	return limit
}

// guest and guest_nice are left out: they are already counted in user and nice.
func parseProcStat(data []byte) (busy, total float64, ncpu int) {
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || !strings.HasPrefix(fields[0], "cpu") {
			continue
		}
		if fields[0] != "cpu" {
			ncpu++
			continue
		}
		var idle float64
		for i, f := range fields[1:] {
			if i >= 8 {
				break
			}
			v, err := strconv.ParseFloat(f, 64)
			if err != nil {
				continue
			}
			total += v
			if i == 3 || i == 4 { // idle, iowait
				idle += v
			}
		}
		busy = total - idle
	}
	return busy, total, ncpu
}

// Keys keep their trailing colon when they have one, as in /proc/meminfo.
func parseKeyValues(data []byte) map[string]int64 {
	values := map[string]int64{}
	s := bufio.NewScanner(bytes.NewReader(data))
	for s.Scan() {
		fields := strings.Fields(s.Text())
		if len(fields) < 2 {
			continue
		}
		if v, err := strconv.ParseInt(fields[1], 10, 64); err == nil {
			values[fields[0]] = v
		}
	}
	return values
}

// parsePressureSome returns the "some" total stall time of a PSI file, in seconds.
func parsePressureSome(data []byte) float64 {
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || fields[0] != "some" {
			continue
		}
		for _, f := range fields[1:] {
			if v, ok := strings.CutPrefix(f, "total="); ok {
				usec, err := strconv.ParseInt(v, 10, 64)
				if err != nil {
					return 0
				}
				return float64(usec) / 1e6
			}
		}
	}
	return 0
}

// parseInt parses a single value file; "max" and anything unparsable give zero.
func parseInt(data []byte) int64 {
	v, err := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
	if err != nil {
		return 0
	}
	return v
}

func readFile(path string) []byte {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return data
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
