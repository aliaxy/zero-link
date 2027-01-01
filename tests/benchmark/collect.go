//go:build bench

package benchmark

import (
	"context"
	"io"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/aliaxy/zero-link/tests/internal/testenv"
)

func observe(ctx context.Context, ep testenv.Endpoint) observation {
	var o observation
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ps", "-p", strconv.Itoa(ep.PID), "-o", "pcpu=,rss=")
	cmd.Env = []string{"LC_ALL=C"}
	if raw, err := cmd.Output(); err == nil {
		if fields := strings.Fields(string(raw)); len(fields) == 2 {
			cpu, e1 := strconv.ParseFloat(fields[0], 64)
			mem, e2 := strconv.Atoi(fields[1])
			if e1 == nil && e2 == nil {
				o.Process = &process{cpu, mem}
			}
		}
	}
	client := testenv.LocalHTTPClient(time.Second)
	defer client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ep.MetricsURL, nil)
	if err != nil {
		return o
	}
	resp, err := client.Do(req)
	if err != nil {
		return o
	}

	if resp.StatusCode == http.StatusOK {
		o.Metrics, err = metrics(io.LimitReader(resp.Body, 2<<20))
	}
	if closeErr := resp.Body.Close(); err != nil || closeErr != nil {
		o.Metrics = nil
	}
	return o
}

func collect(ctx context.Context, info *testenv.Observation, stage string) sample {
	s := sample{UTC: time.Now().UTC(), Stage: stage}
	s.API = observe(ctx, info.API)
	s.RPC = observe(ctx, info.RPC)
	for _, service := range []*observation{&s.API, &s.RPC} {
		if service.Process == nil {
			service.Missing = append(service.Missing, "ps")
		}
		service.check(goroutines)
	}
	s.API.check(depth, drops)
	s.RPC.check(eventError)
	s.RPC.check(rpcRequired...)
	return s
}
