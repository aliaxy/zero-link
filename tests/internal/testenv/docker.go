//go:build integration || bench

package testenv

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
	tc "github.com/testcontainers/testcontainers-go"
)

// DockerInfo contains the resource limits advertised by the validated daemon.
type DockerInfo struct {
	ServerVersion string
	CPUs          int
	MemoryBytes   int64
}

// Check the daemon endpoint before tc.Run. Container.Host can be overridden
// independently of the Docker client and cannot establish where Docker runs.
func checkDocker(ctx context.Context, metadata *DockerInfo) (err error) {
	if value := os.Getenv("RYUK_PORT"); value != "" {
		if _, err := network.ParsePort(value + "/tcp"); err != nil {
			return errors.New("invalid RYUK_PORT for the Docker reaper")
		}
	}
	cfg := tc.ReadConfig().Config
	host := os.Getenv("DOCKER_HOST")
	for _, endpoint := range []string{cfg.TestcontainersHost, host, cfg.Host} {
		if endpoint != "" && !localEndpoint(endpoint) {
			return errors.New("isolated stores require a local Docker daemon")
		}
	}
	if override, set := os.LookupEnv("TESTCONTAINERS_HOST_OVERRIDE"); set && !loopback(override) {
		return errors.New("TESTCONTAINERS_HOST_OVERRIDE must point to loopback")
	}

	// Prime discovery and Info with a deadline. Otherwise the provider first
	// resolves them with context.Background, even when tc.Run has a deadline.
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	docker, err := discoverDocker(ctx)
	if err != nil {
		return errors.Join(ctx.Err(), fmt.Errorf("discover local Docker daemon: %w", err))
	}
	defer func() { err = errors.Join(err, docker.Close()) }()
	actual := docker.DaemonHost()
	if !localEndpoint(actual) || (host != "" && host != actual) || (cfg.Host != "" && cfg.Host != actual) ||
		(cfg.TestcontainersHost != "" && cfg.TestcontainersHost != actual) {
		return errors.New("resolved Docker endpoint conflicts with local Docker configuration")
	}
	info, err := docker.Info(ctx, client.InfoOptions{})
	if err != nil {
		return fmt.Errorf("check local Docker daemon: %w", err)
	}
	if metadata != nil {
		*metadata = DockerInfo{
			ServerVersion: info.Info.ServerVersion, CPUs: int(info.Info.NCPU), MemoryBytes: info.Info.MemTotal,
		}
	}
	_, err = docker.Ping(ctx, client.PingOptions{})
	return errors.Join(ctx.Err(), err)
}

// Testcontainers' MustExtractDockerSocket panics on a failed Docker Info
// request. Convert that discovery error into a normal startup failure.
func discoverDocker(ctx context.Context) (docker *tc.DockerClient, err error) {
	defer func() {
		if cause := recover(); cause != nil {
			var ok bool
			if err, ok = cause.(error); !ok {
				panic(cause)
			}
		}
	}()
	return tc.NewDockerClientWithOpts(ctx)
}

func loopback(host string) bool {
	return host == "localhost" || host == "127.0.0.1"
}

func localEndpoint(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	switch u.Scheme {
	case "unix":
		return u.Host == "" && filepath.IsAbs(u.Path)
	case "tcp":
		return loopback(u.Hostname()) && u.Port() != "" && u.Path == ""
	}
	return false
}

// Docker can accept a create request and lose its response before we get
// the handle. Inspect by per-run name and remove by immutable ID only after
// checking the owner. This also works if listing containers is unresponsive.
func removeUnclaimed(name, runID string) (err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	docker, err := discoverDocker(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, docker.Close()) }()
	info, err := docker.ContainerInspect(ctx, name, client.ContainerInspectOptions{})
	if errdefs.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect unclaimed %s: %w", name, err)
	}
	c := info.Container
	if c.ID == "" || c.Config == nil || c.Config.Labels[RunLabel] != runID {
		return fmt.Errorf("cannot verify ownership of %s", name)
	}
	_, err = docker.ContainerRemove(ctx, c.ID, client.ContainerRemoveOptions{Force: true, RemoveVolumes: true})
	if errdefs.IsNotFound(err) {
		return nil
	}
	return err
}

func terminate(c *tc.DockerContainer) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// The local debug command may already have removed the container.
	if err := c.Terminate(ctx); err != nil && !errdefs.IsNotFound(err) {
		return fmt.Errorf("remove container %s: %w", c.GetContainerID(), err)
	}
	return nil
}
