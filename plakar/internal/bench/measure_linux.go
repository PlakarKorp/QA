// Copyright (c) 2026 PlakarKorp
// ISC License (see LICENSE)

package bench

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	cgroupRoot     = "/sys/fs/cgroup"
	sampleInterval = 500 * time.Millisecond
	userHZ         = 100
)

// cgroup holds plakar with the plugins and the cached daemon it spawns, so that
// they are measured, and stopped, together.
type cgroup struct{ path string }

func newCgroup(name string) (*cgroup, error) {
	c := &cgroup{filepath.Join(cgroupRoot, "plakar-bench-"+name)}
	if err := c.remove(); err != nil {
		return nil, err
	}
	return c, os.Mkdir(c.path, 0o755)
}

// remove kills what is left in the group, then deletes it.
func (c *cgroup) remove() error {
	if _, err := os.Stat(c.path); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err := os.WriteFile(filepath.Join(c.path, "cgroup.kill"), []byte("1"), 0); err != nil {
		return fmt.Errorf("kill cgroup: %w", err)
	}
	// Killed processes take a moment to leave, and rmdir is busy until then.
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	deadline := time.After(30 * time.Second)
	for {
		err := os.Remove(c.path)
		if err == nil || !errors.Is(err, syscall.EBUSY) {
			return err
		}
		select {
		case <-tick.C:
		case <-deadline:
			return fmt.Errorf("remove cgroup: %w", err)
		}
	}
}

// run runs cmd in the group.
func (c *cgroup) run(cmd *exec.Cmd) error {
	dir, err := os.Open(c.path)
	if err != nil {
		return err
	}
	defer dir.Close()
	cmd.SysProcAttr = &syscall.SysProcAttr{UseCgroupFD: true, CgroupFD: int(dir.Fd())}
	return cmd.Run()
}

// rss returns the resident memory of the group, by process name.
func (c *cgroup) rss() map[string]uint64 {
	out := map[string]uint64{}
	pids, err := os.ReadFile(filepath.Join(c.path, "cgroup.procs"))
	if err != nil {
		return out
	}
	for _, pid := range strings.Fields(string(pids)) {
		// A process may exit between the listing and these reads.
		statm, err := os.ReadFile("/proc/" + pid + "/statm")
		if err != nil {
			continue
		}
		fields := strings.Fields(string(statm))
		if len(fields) < 2 {
			continue
		}
		pages, _ := strconv.ParseUint(fields[1], 10, 64)
		comm, _ := os.ReadFile("/proc/" + pid + "/comm")
		cmdline, _ := os.ReadFile("/proc/" + pid + "/cmdline")
		out[processName(string(comm), cmdline)] += pages * uint64(os.Getpagesize())
	}
	return out
}

func processName(comm string, cmdline []byte) string {
	args := strings.Split(strings.TrimRight(string(cmdline), "\x00"), "\x00")
	if args[len(args)-1] == "cached" {
		return "cached"
	}
	return strings.TrimSpace(comm)
}

// cpuTime returns the user and system seconds a cgroup has used.
func cpuTime(path string) (user, sys float64, err error) {
	b, err := os.ReadFile(filepath.Join(path, "cpu.stat"))
	if err != nil {
		return 0, 0, err
	}
	for line := range strings.Lines(string(b)) {
		k, v, _ := strings.Cut(strings.TrimSpace(line), " ")
		usec, _ := strconv.ParseFloat(v, 64)
		switch k {
		case "user_usec":
			user = usec / 1e6
		case "system_usec":
			sys = usec / 1e6
		}
	}
	return user, sys, nil
}

// machineCPU is the first line of /proc/stat, in seconds.
type machineCPU struct{ user, sys, iowait, steal float64 }

func readMachineCPU() (machineCPU, error) {
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return machineCPU{}, err
	}
	line, _, _ := bytes.Cut(b, []byte("\n"))
	return parseMachineCPU(string(line))
}

func parseMachineCPU(line string) (machineCPU, error) {
	f := strings.Fields(line)
	if len(f) < 9 || f[0] != "cpu" {
		return machineCPU{}, fmt.Errorf("unexpected /proc/stat line %q", line)
	}
	v := make([]float64, 9)
	for i := 1; i < 9; i++ {
		ticks, err := strconv.ParseFloat(f[i], 64)
		if err != nil {
			return machineCPU{}, err
		}
		v[i] = ticks / userHZ
	}
	// user+nice, system+irq+softirq, iowait, steal
	return machineCPU{v[1] + v[2], v[3] + v[6] + v[7], v[5], v[8]}, nil
}

// sample records the machine and the group until ctx is done.
func (c *cgroup) sample(ctx context.Context) ([]Sample, error) {
	start := time.Now()
	last := start
	prev, err := readMachineCPU()
	if err != nil {
		return nil, err
	}
	var out []Sample
	tick := time.NewTicker(sampleInterval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return out, nil
		case <-tick.C:
		}
		now := time.Now()
		cur, err := readMachineCPU()
		if err != nil {
			return out, err
		}
		dt := now.Sub(last).Seconds()
		out = append(out, Sample{
			T:      now.Sub(start).Seconds(),
			RSS:    c.rss(),
			User:   (cur.user - prev.user) / dt,
			Sys:    (cur.sys - prev.sys) / dt,
			IOWait: (cur.iowait - prev.iowait) / dt,
			Steal:  (cur.steal - prev.steal) / dt,
		})
		prev, last = cur, now
	}
}

func peakRSS(samples []Sample) uint64 {
	var peak uint64
	for _, s := range samples {
		var sum uint64
		for _, v := range s.RSS {
			sum += v
		}
		peak = max(peak, sum)
	}
	return peak
}

// profiler is a running bpftrace, sampling every CPU.
type profiler struct {
	cmd    *exec.Cmd
	out    string
	stderr chan []string
}

// profileScript derives from Martin Pieuchot's goprof.bt.
//
// bpftrace resolves a stack when it prints it, by which time short-lived
// processes are gone. The uprobes print one stack from each process while it is
// alive, which caches the symbols of its binary. They need
// BPFTRACE_CACHE_USER_SYMBOLS=PER_PID.
func profileScript(binaries []string) string {
	var b strings.Builder
	b.WriteString(`let @ = percpuhash(524288);
profile:hz:99 /pid != 0 && comm != "bpftrace"/ { @[kstack, ustack, comm] = count() }
`)
	for _, bin := range binaries {
		fmt.Fprintf(&b, "uprobe:%q:runtime.goexit.abi0+1 /!@seen[pid]/ { @seen[pid] = 1; printf(\"cache %%s %%s\\n\", comm, ustack); }\n", bin)
	}
	b.WriteString("END { clear(@seen); }\n")
	return b.String()
}

func startProfiler(dir string, binaries []string) (*profiler, error) {
	script := filepath.Join(dir, "profile.bt")
	if err := os.WriteFile(script, []byte(profileScript(binaries)), 0o644); err != nil {
		return nil, err
	}
	p := &profiler{out: filepath.Join(dir, "stacks.txt"), stderr: make(chan []string, 1)}
	p.cmd = exec.Command("bpftrace", "-o", p.out, script)
	p.cmd.Env = append(os.Environ(), "BPFTRACE_CACHE_USER_SYMBOLS=PER_PID")
	stderr, err := p.cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := p.cmd.Start(); err != nil {
		return nil, fmt.Errorf("start bpftrace: %w", err)
	}
	ready := make(chan struct{})
	go func() {
		var lines []string
		attached := false
		sc := bufio.NewScanner(stderr)
		for sc.Scan() {
			if !attached && strings.HasPrefix(sc.Text(), "Attached") {
				attached = true
				close(ready)
				continue
			}
			lines = append(lines, sc.Text())
		}
		p.stderr <- collapse(lines)
	}()
	select {
	case <-ready:
		return p, nil
	case lines := <-p.stderr:
		p.cmd.Wait()
		return nil, fmt.Errorf("bpftrace exited: %s", strings.Join(lines, "; "))
	case <-time.After(time.Minute):
		p.cmd.Process.Kill()
		p.cmd.Wait()
		return nil, errors.New("bpftrace did not attach within a minute")
	}
}

// stop ends the profile and returns what bpftrace complained about.
func (p *profiler) stop() ([]string, error) {
	if err := p.cmd.Process.Signal(os.Interrupt); err != nil {
		return nil, err
	}
	lines := <-p.stderr
	if err := p.cmd.Wait(); err != nil {
		return lines, fmt.Errorf("bpftrace: %w", err)
	}
	return lines, nil
}
