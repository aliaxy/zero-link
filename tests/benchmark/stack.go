//go:build bench

package benchmark

import "github.com/aliaxy/zero-link/tests/internal/testenv"

const redirectQuota = 1000

func init() {
	testenv.BenchmarkSupervisor(redirectQuota, seed, runGenerator)
}
