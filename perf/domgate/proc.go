package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// clkTck is the Linux clock-ticks-per-second (_SC_CLK_TCK). 100 on every mainstream
// Linux/glibc configuration; the harness labels CPU as localhost-valid, and a wrong
// tick rate would scale DOM and tile identically (the comparison is unaffected).
const clkTck = 100.0

// procStat is the parsed subset of /proc/<pid>/stat this harness needs.
type procStat struct {
	pid   int
	ppid  int
	utime uint64 // clock ticks in user mode
	stime uint64 // clock ticks in kernel mode
	cmd   string
}

// readAllStats snapshots every readable /proc/<pid>/stat.
func readAllStats() map[int]procStat {
	out := map[int]procStat{}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return out
	}
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		b, err := os.ReadFile(filepath.Join("/proc", e.Name(), "stat"))
		if err != nil {
			continue
		}
		s := string(b)
		// comm is in parens and may contain spaces/parens; split on the LAST ')'.
		close := strings.LastIndexByte(s, ')')
		if close < 0 {
			continue
		}
		open := strings.IndexByte(s, '(')
		comm := ""
		if open >= 0 && close > open {
			comm = s[open+1 : close]
		}
		fields := strings.Fields(s[close+1:])
		// After comm: state(0) ppid(1) ... utime(11) stime(12) (0-indexed here).
		if len(fields) < 13 {
			continue
		}
		ppid, _ := strconv.Atoi(fields[1])
		utime, _ := strconv.ParseUint(fields[11], 10, 64)
		stime, _ := strconv.ParseUint(fields[12], 10, 64)
		out[pid] = procStat{pid: pid, ppid: ppid, utime: utime, stime: stime, cmd: comm}
	}
	return out
}

// serverBrowserPIDs returns the server-side Chromium process set: every process
// whose cmdline carries --user-data-dir under rootDir (the seed main browsers),
// plus all their descendants (zygote/gpu/renderer children). The CLIENT browser
// uses a UserDataDir OUTSIDE rootDir, so it is never included — clean attribution
// without a private PID accessor.
func serverBrowserPIDs(rootDir string) map[int]bool {
	stats := readAllStats()
	seeds := map[int]bool{}
	entries, _ := os.ReadDir("/proc")
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		b, err := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		if err != nil {
			continue
		}
		cl := strings.ReplaceAll(string(b), "\x00", " ")
		if strings.Contains(cl, rootDir) {
			seeds[pid] = true
		}
	}
	// Expand to all descendants of the seeds.
	children := map[int][]int{}
	for pid, st := range stats {
		children[st.ppid] = append(children[st.ppid], pid)
	}
	result := map[int]bool{}
	var walk func(int)
	walk = func(pid int) {
		if result[pid] {
			return
		}
		result[pid] = true
		for _, c := range children[pid] {
			walk(c)
		}
	}
	for s := range seeds {
		walk(s)
	}
	return result
}

// rssKB sums VmRSS (kB) across the given PIDs from /proc/<pid>/status.
func rssKB(pids map[int]bool) uint64 {
	var total uint64
	for pid := range pids {
		b, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "status"))
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(line, "VmRSS:") {
				f := strings.Fields(line)
				if len(f) >= 2 {
					if v, err := strconv.ParseUint(f[1], 10, 64); err == nil {
						total += v
					}
				}
				break
			}
		}
	}
	return total
}

// cpuTicks sums utime+stime (ticks) across the given PIDs.
func cpuTicks(pids map[int]bool) uint64 {
	stats := readAllStats()
	var total uint64
	for pid := range pids {
		if st, ok := stats[pid]; ok {
			total += st.utime + st.stime
		}
	}
	return total
}

// selfCPUTicks returns the harness (server Go) process utime+stime in ticks —
// the Go-side forwarding+rewrite (DOM) vs tile-packing (tile) cost.
func selfCPUTicks() uint64 {
	b, err := os.ReadFile("/proc/self/stat")
	if err != nil {
		return 0
	}
	s := string(b)
	close := strings.LastIndexByte(s, ')')
	if close < 0 {
		return 0
	}
	fields := strings.Fields(s[close+1:])
	if len(fields) < 13 {
		return 0
	}
	utime, _ := strconv.ParseUint(fields[11], 10, 64)
	stime, _ := strconv.ParseUint(fields[12], 10, 64)
	return utime + stime
}

// ticksToMS converts CPU ticks to milliseconds.
func ticksToMS(ticks uint64) float64 { return float64(ticks) / clkTck * 1000.0 }
