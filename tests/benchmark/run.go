//go:build bench

package benchmark

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/aliaxy/zero-link/tests/internal/testenv"
)

const workload = "tests/benchmark/workload.js"

type report struct {
	ID, Revision, WorkloadSHA256, Seed, Go, K6, Platform string
	CPUs, Links, SampleSeconds, DrainSeconds             int
	Stack                                                *testenv.Manifest
	Started, Stopped                                     time.Time
	Traffic                                              *traffic
	Accounting                                           ledger
	Samples                                              []sample
	MissingRequired                                      []string
	Outcome                                              string
	FailedAt                                             string
}

func version(ctx context.Context, name string, args ...string) string {
	out, err := exec.CommandContext(ctx, name, args...).Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(out))
}

// Run executes exactly one attempt. Keep incomplete evidence even when the workload fails.
func Run(ctx context.Context) (err error) {
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	base := filepath.Join(root, ".cache", "benchmarks")
	if err := os.MkdirAll(base, 0o700); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(base, time.Now().UTC().Format("20060102T150405Z-"))
	if err != nil {
		return err
	}
	fmt.Println("Benchmark evidence:", dir)
	r := report{
		ID: filepath.Base(dir), Revision: version(ctx, "git", "describe", "--always", "--dirty", "--abbrev=40"),
		Seed: seedVersion, Links: linkCount, Go: runtime.Version(), K6: version(ctx, "k6", "version"),
		Platform: runtime.GOOS + "/" + runtime.GOARCH, CPUs: runtime.NumCPU(),
		SampleSeconds: int(sampleInterval / time.Second), DrainSeconds: int(drainLimit / time.Second),
	}
	defer func() {
		r.MissingRequired = missingEvidence(r.Started, r.Samples)
		r.Outcome = "complete"
		if err != nil {
			r.Outcome = "incomplete"
		} else {
			r.FailedAt = ""
		}
		data, e := json.MarshalIndent(r, "", "  ")
		if e == nil {
			e = os.WriteFile(filepath.Join(dir, "report.json"), data, 0o600)
		}
		err = errors.Join(err, e)
	}()
	r.FailedAt = "workload"
	js, err := os.ReadFile(workload)
	if err != nil {
		return err
	}
	r.WorkloadSHA256 = fmt.Sprintf("%x", sha256.Sum256(js))
	if r.K6 == "unknown" {
		return errors.New("k6 unavailable")
	}
	r.FailedAt = "setup"
	stack, err := testenv.StartBenchmark(ctx, root)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, stack.Close()) }()
	if stack.Observation == nil || stack.Observation.RedirectQuota != redirectQuota {
		return errors.New("invalid benchmark fixture")
	}
	r.Stack = &stack.Observation.Manifest
	r.FailedAt = "initial snapshot"
	db, err := sql.Open("mysql", stack.MySQLDSN)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	ctx = stack.Context
	initial, err := snapshot(ctx, db)
	if err != nil {
		return errors.New("initial database snapshot failed")
	}
	r.Accounting.Initial = &initial
	r.Samples = append(r.Samples, collect(ctx, stack.Observation, "initial"))
	if initial.Events != 0 || initial.DailyPV != 0 {
		return errors.New("unexpected pre-existing visits")
	}
	r.FailedAt = "k6"
	loadErr := r.load(ctx, dir, stack)
	if r.Stopped.IsZero() {
		return loadErr
	}
	r.FailedAt = "collection"
	var parsed traffic
	raw, readErr := os.Open(filepath.Join(dir, "k6.json"))
	if readErr == nil {
		parsed, readErr = readTraffic(raw)
		readErr = errors.Join(readErr, raw.Close())
	}
	if readErr == nil {
		r.Traffic = &parsed
	}
	observed := r.Traffic
	if loadErr != nil {
		observed = nil
	}
	drainErr := r.Accounting.drain(ctx, r.Stopped, observed, db)
	if drainErr != nil {
		drainErr = errors.New("drain deadline or database error")
	}
	r.Samples = append(r.Samples, collect(ctx, stack.Observation, "final"))
	if r.Traffic == nil {
		fmt.Println("Measurement unavailable, accounting unknown")
	} else {
		m := r.Traffic.Measurement
		resolved := "unknown"
		if r.Accounting.Resolved != nil {
			resolved = strconv.FormatBool(*r.Accounting.Resolved)
		}
		fmt.Printf("Measurement: %d/%d exact redirects, %.2f/s, %d drops, accounting resolved=%s\n",
			m.Exact, m.Scheduled, m.CorrectPerSecond, m.Dropped, resolved)
	}
	assessment := evaluate(parsed, r.Accounting, r.Started, r.Samples)
	switch {
	case loadErr != nil:
		r.FailedAt = "k6"
	case readErr != nil:
		r.FailedAt = "k6 output"
	case drainErr != nil:
		r.FailedAt = "drain"
	case assessment != nil:
		r.FailedAt = assessment.Error()
	default:
		r.FailedAt = "cleanup"
	}
	return errors.Join(loadErr, readErr, drainErr, assessment, context.Cause(ctx))
}

// runGenerator runs in the service supervisor. Its context is cancelled on owner EOF.
func runGenerator(ctx context.Context, dir, apiURL string) (stopped time.Time, err error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	log, err := os.OpenFile(filepath.Join(dir, "k6.log"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return time.Now().UTC(), err
	}
	defer func() { err = errors.Join(err, log.Close()) }()
	cmd := exec.CommandContext(ctx, "k6", "run", "--quiet", "--no-color", "--no-usage-report",
		"--out", "json="+filepath.Join(dir, "k6.json"),
		"-e", "BENCH_RATE="+strconv.Itoa(arrivalsPerSecond),
		"-e", "BENCH_WARMUP_SECONDS="+strconv.Itoa(warmupSeconds),
		"-e", "BENCH_MEASUREMENT_SECONDS="+strconv.Itoa(measurementSeconds),
		"-e", "BENCH_URL="+apiURL+"/"+hotCode, "-e", "BENCH_LOCATION="+destination, workload)
	cmd.Env = []string{"HOME=" + dir, "XDG_CONFIG_HOME=" + dir}
	cmd.Stdout, cmd.Stderr = log, log
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Start(); err != nil {
		return time.Now().UTC(), err
	}
	err = cmd.Wait()
	return time.Now().UTC(), err
}

func (r *report) load(ctx context.Context, dir string, stack *testenv.Stack) error {
	r.Started = time.Now().UTC()
	done, err := stack.StartLoad(dir)
	if err != nil {
		return err
	}
	tick := time.NewTicker(sampleInterval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case result := <-done:
			r.Stopped = result.Stopped
			if result.Failed || result.Stopped.IsZero() {
				return errors.New("k6 failed, inspect k6.log")
			}
			return nil
		case now := <-tick.C:
			stage := stageAt(now.Sub(r.Started))
			r.Samples = append(r.Samples, collect(ctx, stack.Observation, stage))
		}
	}
}
