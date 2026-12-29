// Copyright (c) 2026 PlakarKorp
// ISC License (see LICENSE)

package bench

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	s3Endpoint   = "127.0.0.1:9100"
	corpusBucket = "korpus"
	storeBucket  = "bench-store"
	peerBucket   = "bench-peer"
	filesBucket  = "bench-restore"
	minioGroup   = cgroupRoot + "/system.slice/minio.service"
)

// Scenarios are what a run measures, as source-store. A restore goes back to
// where the source is, and the peer of a sync is where the store is.
var Scenarios = []string{"fs-fs", "s3-fs", "fs-s3"}

// Ops are the operations of a scenario, in the order they run.
var Ops = []string{"backup-1", "backup-2", "check", "restore", "sync"}

// Runner measures plakar on this machine. Root is the directory rig/install.sh
// laid out.
type Runner struct {
	Root      string
	Ref       string
	Scenarios []string
	CPUs      []int
	Timeout   time.Duration

	accessKey, secretKey string
	plugin               string
}

func (r *Runner) path(elem ...string) string {
	return filepath.Join(append([]string{r.Root}, elem...)...)
}

func (r *Runner) plakar() string { return r.path("bin", "plakar") }

// Results is where the runs and the report live.
func (r *Runner) Results() string { return r.path("results") }

// Run builds plakar and measures every scenario. A scenario that fails is
// recorded in the run, and the others still go ahead.
func (r *Runner) Run(ctx context.Context) (*Run, error) {
	lock, err := os.OpenFile(r.path("lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return nil, fmt.Errorf("another run is in progress: %w", err)
	}

	r.accessKey, r.secretKey = os.Getenv("MINIO_ROOT_USER"), os.Getenv("MINIO_ROOT_PASSWORD")
	if r.accessKey == "" || r.secretKey == "" {
		return nil, errors.New("MINIO_ROOT_USER and MINIO_ROOT_PASSWORD must be set")
	}

	run := &Run{Started: time.Now().UTC(), Ref: r.Ref}
	if err := r.build(ctx, run); err != nil {
		return nil, err
	}
	run.ID = run.Started.Format("20060102-150405") + "-" + run.Commit[:9]
	if run.Host, err = r.host(); err != nil {
		return nil, err
	}
	if run.Corpus, err = r.corpus(ctx); err != nil {
		return nil, err
	}

	dir := filepath.Join(r.Results(), run.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	for _, scenario := range r.Scenarios {
		for _, cpus := range r.CPUs {
			save := func(res Result) error {
				run.Results = append(run.Results, res)
				return run.Save(dir)
			}
			if err := r.scenario(ctx, dir, scenario, cpus, save); err != nil {
				return nil, fmt.Errorf("%s on %d cpus: %w", scenario, cpus, err)
			}
			if ctx.Err() != nil {
				return run, ctx.Err()
			}
		}
	}
	return run, nil
}

func output(ctx context.Context, dir, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(string(out)), nil
}

// build compiles plakar at the requested ref, and the S3 integration at main.
func (r *Runner) build(ctx context.Context, run *Run) error {
	src, integrations := r.path("src", "plakar"), r.path("src", "integrations")
	steps := []struct {
		dir  string
		args []string
	}{
		{src, []string{"git", "fetch", "-q", "--", "origin", r.Ref}},
		{src, []string{"git", "checkout", "-q", "--detach", "FETCH_HEAD"}},
		{src, []string{"go", "build", "-o", r.plakar(), "."}},
		{integrations, []string{"git", "fetch", "-q", "origin", "main"}},
		{integrations, []string{"git", "checkout", "-q", "--detach", "FETCH_HEAD"}},
		{filepath.Join(integrations, "s3"), []string{"make", "clean", "package", "PLAKAR=" + r.plakar()}},
	}
	for _, s := range steps {
		log.Printf("build: %s", strings.Join(s.args, " "))
		if _, err := output(ctx, s.dir, s.args[0], s.args[1:]...); err != nil {
			return err
		}
	}

	var err error
	if run.Commit, err = output(ctx, src, "git", "rev-parse", "HEAD"); err != nil {
		return err
	}
	if run.S3, err = output(ctx, integrations, "git", "rev-parse", "HEAD"); err != nil {
		return err
	}
	if run.Kloset, err = output(ctx, src, "go", "list", "-m", "-f", "{{.Version}}", "github.com/PlakarKorp/kloset"); err != nil {
		return err
	}
	if run.Version, err = output(ctx, src, r.plakar(), "version"); err != nil {
		return err
	}
	pkgs, err := filepath.Glob(filepath.Join(integrations, "s3", "s3_*.ptar"))
	if err != nil {
		return err
	}
	if len(pkgs) != 1 {
		return fmt.Errorf("expected one S3 package, found %d", len(pkgs))
	}
	r.plugin = pkgs[0]
	return nil
}

func (r *Runner) host() (Host, error) {
	h := Host{CPUs: runtime.NumCPU()}
	cpuinfo, err := os.ReadFile("/proc/cpuinfo")
	if err != nil {
		return h, err
	}
	if m := regexp.MustCompile(`(?m)^model name\s*: (.*)$`).FindSubmatch(cpuinfo); m != nil {
		h.Model = string(m[1])
	}
	meminfo, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return h, err
	}
	if m := regexp.MustCompile(`(?m)^MemTotal:\s*(\d+) kB$`).FindSubmatch(meminfo); m != nil {
		kb, _ := strconv.ParseUint(string(m[1]), 10, 64)
		h.Memory = kb << 10
	}
	release, err := os.ReadFile("/proc/sys/kernel/osrelease")
	if err != nil {
		return h, err
	}
	h.Kernel = strings.TrimSpace(string(release))
	osrelease, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return h, err
	}
	if m := regexp.MustCompile(`(?m)^PRETTY_NAME="(.*)"$`).FindSubmatch(osrelease); m != nil {
		h.OS = string(m[1])
	}
	h.FS, err = output(context.Background(), "/", "stat", "-f", "-c", "%T", r.Root)
	return h, err
}

func (r *Runner) corpus(ctx context.Context) (Corpus, error) {
	c := Corpus{}
	var err error
	if c.Commit, err = output(ctx, r.path("korpus"), "git", "rev-parse", "HEAD"); err != nil {
		return c, err
	}
	c.Files, c.Bytes, err = treeSize(r.path("korpus"))
	return c, err
}

func treeSize(root string) (files, size int64, err error) {
	err = filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		files++
		size += info.Size()
		return nil
	})
	return files, size, err
}

// warm reads a tree so that it is in the page cache. The disk is network
// storage: reading from it would measure the network, not plakar.
func warm(ctx context.Context, root string) error {
	paths := make(chan string, 1024)
	errs := make(chan error, 1)
	var wg sync.WaitGroup
	for range 4 * runtime.NumCPU() {
		wg.Go(func() {
			for p := range paths {
				if err := readFile(p); err != nil {
					select {
					case errs <- err:
					default:
					}
				}
			}
		})
	}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			paths <- p
		}
		return ctx.Err()
	})
	close(paths)
	wg.Wait()
	select {
	case rerr := <-errs:
		return errors.Join(err, rerr)
	default:
		return err
	}
}

func readFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(io.Discard, f)
	return err
}

func (r *Runner) mc(ctx context.Context, args ...string) error {
	cmd := exec.CommandContext(ctx, "mc", append([]string{"--quiet"}, args...)...)
	cmd.Env = append(os.Environ(), fmt.Sprintf("MC_HOST_bench=http://%s:%s@%s", r.accessKey, r.secretKey, s3Endpoint))
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("mc %s: %w: %s", args[0], err, strings.TrimSpace(string(out)))
	}
	return nil
}

// place is where a store, or the files of a restore, go.
type place struct {
	arg string // what plakar is told
	dir string // where the bytes end up
}

// scenario runs every operation on a new store, starting from an empty plakar
// home, and hands each result to save. An operation that fails is a result: the
// error is for what keeps the scenario from running.
func (r *Runner) scenario(ctx context.Context, dir, scenario string, cpus int, save func(Result) error) (err error) {
	if !slices.Contains(Scenarios, scenario) {
		return errors.New("unknown scenario")
	}
	sourceKind, storeKind, _ := strings.Cut(scenario, "-")

	// The home isolates the run. The -configdir family of options does not:
	// plakar does not pass -datadir on to cached, which then misses the plugins.
	work := r.path("work")
	if err := os.RemoveAll(work); err != nil {
		return err
	}
	if err := r.dropBuckets(ctx); err != nil {
		return err
	}
	// Stores are encrypted, as they are by default, and do not outlive this call.
	passphrase := rand.Text()
	home, tmp := filepath.Join(work, "home"), filepath.Join(work, "tmp")
	for _, d := range []string{home, tmp} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
	}
	group, err := newCgroup("run")
	if err != nil {
		return err
	}
	defer func() {
		clean := context.WithoutCancel(ctx)
		err = errors.Join(err, group.remove(), os.RemoveAll(work), r.dropBuckets(clean))
	}()

	command := func(ctx context.Context, args ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, r.plakar(), args...)
		cmd.Dir = work
		cmd.Env = []string{"HOME=" + home, "TMPDIR=" + tmp, "PATH=" + os.Getenv("PATH"),
			"PLAKAR_PASSPHRASE=" + passphrase, "DISABLE_SECURITY_CHECK=1"}
		return cmd
	}
	setup := func(args ...string) error {
		cmd := command(ctx, args...)
		var out strings.Builder
		cmd.Stdout, cmd.Stderr = &out, &out
		if err := group.run(cmd); err != nil {
			// args may hold the S3 keys: name the subcommand only.
			return fmt.Errorf("plakar %s: %w: %s", args[0], err, strings.TrimSpace(out.String()))
		}
		return nil
	}
	// add configures a named location of the given kind.
	add := func(what, name, kind, bucket, path string, options ...string) (place, error) {
		p := place{"@" + name, path}
		location := path
		if kind == "s3" {
			p.dir = r.path("minio", bucket)
			location = "s3://" + s3Endpoint + "/" + bucket
			options = append(options, "access_key="+r.accessKey, "secret_access_key="+r.secretKey, "use_tls=false")
		}
		return p, setup(append([]string{what, "add", name, location}, options...)...)
	}

	if err := setup("pkg", "add", "-allow-unsigned", r.plugin); err != nil {
		return err
	}
	source, err := add("source", "korpus", sourceKind, corpusBucket, r.path("korpus"))
	if err != nil {
		return err
	}
	// sync does not use the passphrase of the store to open its peer.
	store, err := add("store", "bench", storeKind, storeBucket, filepath.Join(work, "store"), "passphrase="+passphrase)
	if err != nil {
		return err
	}
	peer, err := add("store", "peer", storeKind, peerBucket, filepath.Join(work, "peer"), "passphrase="+passphrase)
	if err != nil {
		return err
	}
	files, err := add("destination", "files", sourceKind, filesBucket, filepath.Join(work, "restore"))
	if err != nil {
		return err
	}
	for _, p := range []place{store, peer} {
		if err := setup("at", p.arg, "create"); err != nil {
			return err
		}
	}
	if sourceKind == "s3" {
		if err := r.mc(ctx, "mb", "bench/"+filesBucket); err != nil {
			return err
		}
	}

	plugins, err := filepath.Glob(filepath.Join(home, ".cache", "plakar", "plugins", "*", "s3_*", "s3*"))
	if err != nil {
		return err
	}
	if len(plugins) == 0 {
		return errors.New("the S3 plugin is not in plakar's cache")
	}

	backup := []string{"backup", "-no-progress", source.arg}
	ops := map[string]struct {
		args   []string
		reads  string
		writes string
	}{
		"backup-1": {backup, source.dir, store.dir},
		"backup-2": {backup, source.dir, store.dir},
		"check":    {[]string{"check"}, store.dir, ""},
		"restore":  {[]string{"restore", "-to", files.arg}, store.dir, files.dir},
		"sync":     {[]string{"sync", "to", peer.arg}, store.dir, peer.dir},
	}
	m := measurement{
		group: group, dir: dir, work: work,
		binaries: append([]string{r.plakar()}, plugins...),
		s3:       sourceKind == "s3" || storeKind == "s3",
	}
	for _, name := range Ops {
		op := ops[name]
		res := Result{Scenario: scenario, Op: name, CPUs: cpus}
		// Without -quiet, plakar prints a line for each file.
		args := append([]string{"-quiet", "at", store.arg}, op.args...)
		if cpus != runtime.NumCPU() {
			args = append([]string{"-cpu", strconv.Itoa(cpus)}, args...)
		}
		opErr := func() error {
			ctx, cancel := context.WithTimeout(ctx, r.Timeout)
			defer cancel()
			if err := warm(ctx, op.reads); err != nil {
				return fmt.Errorf("warm the input: %w", err)
			}
			stacks, err := m.run(command(ctx, args...), &res)
			if err != nil {
				return err
			}
			if op.writes != "" {
				if _, res.Size, err = treeSize(op.writes); err != nil {
					return err
				}
			}
			return r.flame(ctx, dir, stacks, &res)
		}()
		if opErr != nil {
			res.Error = opErr.Error()
			log.Printf("%s: %v", res.Name(), opErr)
		} else {
			log.Printf("%s: wall %.1fs user %.1fs sys %.1fs", res.Name(), res.Wall, res.User, res.Sys)
		}
		if err := save(res); err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if opErr != nil && name == Ops[0] {
			// The other operations need the snapshot.
			return nil
		}
	}
	return nil
}

func (r *Runner) dropBuckets(ctx context.Context) error {
	for _, b := range []string{storeBucket, peerBucket, filesBucket} {
		if _, err := os.Stat(r.path("minio", b)); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err := r.mc(ctx, "rb", "--force", "bench/"+b); err != nil {
			return err
		}
	}
	return nil
}

// measurement is what the operations of a scenario share. They run in one
// cgroup so that cached lives on between them, as it does for a user.
type measurement struct {
	group     *cgroup
	dir, work string
	binaries  []string
	s3        bool
}

// run measures cmd. It returns the file holding the stacks.
func (m *measurement) run(cmd *exec.Cmd, res *Result) (stacks string, err error) {
	res.Log = res.Name() + ".log"
	logFile, err := os.Create(filepath.Join(m.dir, res.Log))
	if err != nil {
		return "", err
	}
	defer logFile.Close()
	cmd.Stdout, cmd.Stderr = logFile, logFile

	syscall.Sync()
	prof, err := startProfiler(m.work, m.binaries)
	if err != nil {
		return "", err
	}
	user, sys, cpuErr := cpuTime(m.group.path)
	s3User, s3Sys, s3Err := cpuTime(minioGroup)

	sampleCtx, stopSampling := context.WithCancel(context.Background())
	sampled := make(chan error, 1)
	go func() {
		var err error
		res.Samples, err = m.group.sample(sampleCtx)
		sampled <- err
	}()

	start := time.Now()
	runErr := m.group.run(cmd)
	res.Wall = time.Since(start).Seconds()

	userEnd, sysEnd, cpuEndErr := cpuTime(m.group.path)
	res.User, res.Sys = userEnd-user, sysEnd-sys
	if m.s3 {
		u, s, err := cpuTime(minioGroup)
		res.S3CPU = u + s - s3User - s3Sys
		cpuErr = errors.Join(cpuErr, s3Err, err)
	}
	stopSampling()
	sampleErr := <-sampled
	res.PeakRSS = peakRSS(res.Samples)
	notes, profErr := prof.stop()
	res.Notes = notes

	if runErr != nil {
		return "", errors.Join(fmt.Errorf("plakar: %w, see %s", runErr, res.Log), profErr)
	}
	if info, err := logFile.Stat(); err == nil && info.Size() == 0 {
		if err := os.Remove(logFile.Name()); err != nil {
			return "", err
		}
		res.Log = ""
	}
	return prof.out, errors.Join(cpuErr, cpuEndErr, sampleErr, profErr)
}

// flame renders the stacks bpftrace collected.
func (r *Runner) flame(ctx context.Context, dir, stacks string, res *Result) error {
	in, err := os.Open(stacks)
	if err != nil {
		return err
	}
	defer in.Close()
	file, err := os.Create(filepath.Join(dir, res.Name()+".folded.gz"))
	if err != nil {
		return err
	}
	var folded bytes.Buffer
	gz := gzip.NewWriter(file)
	total, err := Fold(in, io.MultiWriter(&folded, gz))
	if err := errors.Join(err, gz.Close(), file.Close()); err != nil {
		return fmt.Errorf("fold stacks: %w", err)
	}
	if total == 0 {
		return errors.New("the profile holds no samples")
	}
	cmd := exec.CommandContext(ctx, r.path("src", "FlameGraph", "flamegraph.pl"),
		"--title", res.Name(), "--width", "1200", "--colors", "java")
	cmd.Stdin = &folded
	var stderr strings.Builder
	cmd.Stderr = &stderr
	svg, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("flamegraph.pl: %w: %s", err, stderr.String())
	}
	if svg, res.FlameRatio, err = fluid(svg); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, res.Name()+".svg"), svg, 0o644); err != nil {
		return err
	}
	res.Flame = res.Name() + ".svg"
	return nil
}
