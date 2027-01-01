//go:build integration || bench

package testenv

// Observation contains benchmark metadata only. The private metrics URLs stay in memory.
type Observation struct {
	API, RPC Endpoint
	Manifest
}

// Manifest contains non-secret store versions and settings safe to retain.
type Manifest struct {
	RunID, MySQLImage, RedisImage, MySQLVersion, RedisVersion string
	RedirectQuota                                             int
	Docker                                                    DockerInfo
}

// Endpoint pairs the supervised process with its private metrics listener.
type Endpoint struct {
	PID        int
	MetricsURL string
}

func endpoint(m metricsConfig, child *service) Endpoint {
	return Endpoint{child.cmd.Process.Pid, "http://" + address(m.Port) + m.Path}
}
