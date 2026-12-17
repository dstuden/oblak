// Package docker runs Deployments as real containers on this machine's Docker
// engine, through the official Go SDK (github.com/moby/moby/client).
//
// Every container carries the label oblak.deployment=<id> and is always looked
// up by that label, never by name (ADR-0002). Names (oblak-<id>) exist only so
// humans can recognise Oblak's containers in `docker ps`.
//
// Ports are published on 127.0.0.1 by default (ADR-0004). The Docker agent
// publishes them on its Docker host's network instead (PublishOn, ADR-0008).
//
// Containers have no restart policy: if one dies, it stays dead, and the
// status sync reports the Deployment as failed. That's what the User should see.
package docker

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"

	"oblak/internal/runtime"
)

// loopback is where Deployments' ports are published by default (ADR-0004).
// Docker writes its own iptables rules, so a host firewall would NOT protect
// ports published on all interfaces.
var loopback = netip.MustParseAddr("127.0.0.1")

const (
	labelDeployment = "oblak.deployment"
	labelManaged    = "oblak.managed"
	stopTimeoutSecs = 10
)

// Runtime runs Deployments on Docker.
type Runtime struct {
	cli       *client.Client
	publishIP netip.Addr
}

var _ runtime.Runtime = (*Runtime)(nil)

// Option configures a Runtime.
type Option func(*Runtime)

// PublishOn publishes Deployments' ports on ip instead of 127.0.0.1. The
// Docker agent uses 0.0.0.0: on a Docker host, Deployments must be reachable
// from the network, and the tenant VLAN's firewall decides from where (ADR-0008).
func PublishOn(ip netip.Addr) Option {
	return func(r *Runtime) { r.publishIP = ip }
}

// New connects to the Docker engine named by the environment (DOCKER_HOST,
// or the default socket) and checks that it answers.
func New(ctx context.Context, opts ...Option) (*Runtime, error) {
	cli, err := client.New(client.FromEnv)
	if err != nil {
		return nil, err
	}
	pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if _, err := cli.Ping(pingCtx, client.PingOptions{}); err != nil {
		cli.Close()
		return nil, fmt.Errorf("docker engine not reachable: %w", err)
	}
	r := &Runtime{cli: cli, publishIP: loopback}
	for _, opt := range opts {
		opt(r)
	}
	return r, nil
}

func (r *Runtime) Close() error { return r.cli.Close() }

func (r *Runtime) Name() string { return "docker" }

func (r *Runtime) Deploy(ctx context.Context, spec runtime.Spec) error {
	if spec.Type != runtime.SourceImage {
		return errors.New("compose files are not supported by the Docker runtime yet")
	}
	if err := r.ensureImage(ctx, spec.Image); err != nil {
		return err
	}
	// Leftovers from an earlier attempt (e.g. a redeploy) would hold the name and port.
	if err := r.Remove(ctx, spec.DeploymentID); err != nil {
		return err
	}

	port, ok := network.PortFrom(uint16(spec.ContainerPort), network.TCP)
	if !ok {
		return fmt.Errorf("invalid container port %d", spec.ContainerPort)
	}
	id := strconv.FormatInt(spec.DeploymentID, 10)

	created, err := r.cli.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name: "oblak-" + id,
		Config: &container.Config{
			Image:        spec.Image,
			Env:          envList(spec.Env),
			ExposedPorts: network.PortSet{port: {}},
			Labels:       map[string]string{labelDeployment: id, labelManaged: "true"},
		},
		HostConfig: &container.HostConfig{
			PortBindings: network.PortMap{port: {{HostIP: r.publishIP, HostPort: strconv.Itoa(spec.HostPort)}}},
			Resources: container.Resources{
				NanoCPUs: int64(spec.CPUs * 1e9),
				Memory:   int64(spec.MemoryMB) << 20,
			},
			RestartPolicy: container.RestartPolicy{Name: container.RestartPolicyDisabled},
		},
	})
	if err != nil {
		return fmt.Errorf("create container: %w", err)
	}
	if _, err := r.cli.ContainerStart(ctx, created.ID, client.ContainerStartOptions{}); err != nil {
		return fmt.Errorf("start container: %w", err)
	}
	return nil
}

// ensureImage pulls the image only if it isn't already on this machine, so
// demos work offline and don't hit registry rate limits.
func (r *Runtime) ensureImage(ctx context.Context, image string) error {
	if _, err := r.cli.ImageInspect(ctx, image); err == nil {
		return nil
	} else if !cerrdefs.IsNotFound(err) {
		return fmt.Errorf("inspect image: %w", err)
	}

	pull, err := r.cli.ImagePull(ctx, image, client.ImagePullOptions{})
	if err != nil {
		return fmt.Errorf("pull %s: %w", image, err)
	}
	if err := pull.Wait(ctx); err != nil {
		return fmt.Errorf("pull %s: %w", image, err)
	}
	return nil
}

func (r *Runtime) Start(ctx context.Context, id int64) error {
	c, err := r.find(ctx, id)
	if err != nil {
		return err
	}
	_, err = r.cli.ContainerStart(ctx, c.ID, client.ContainerStartOptions{})
	return err
}

func (r *Runtime) Stop(ctx context.Context, id int64) error {
	c, err := r.find(ctx, id)
	if err != nil {
		return err
	}
	timeout := stopTimeoutSecs
	_, err = r.cli.ContainerStop(ctx, c.ID, client.ContainerStopOptions{Timeout: &timeout})
	return err
}

func (r *Runtime) Remove(ctx context.Context, id int64) error {
	list, err := r.list(ctx, id)
	if err != nil {
		return err
	}
	for _, c := range list {
		_, err := r.cli.ContainerRemove(ctx, c.ID, client.ContainerRemoveOptions{Force: true, RemoveVolumes: true})
		if err != nil && !cerrdefs.IsNotFound(err) {
			return fmt.Errorf("remove container: %w", err)
		}
	}
	return nil
}

func (r *Runtime) State(ctx context.Context, id int64) (runtime.State, error) {
	c, err := r.find(ctx, id)
	if errors.Is(err, runtime.ErrMissing) {
		return runtime.StateMissing, nil
	}
	if err != nil {
		return "", err
	}
	if c.State == container.StateRunning {
		return runtime.StateRunning, nil
	}
	return runtime.StateNotRunning, nil
}

func (r *Runtime) Logs(ctx context.Context, id int64, tail int) (string, error) {
	c, err := r.find(ctx, id)
	if err != nil {
		return "", err
	}
	logs, err := r.cli.ContainerLogs(ctx, c.ID, client.ContainerLogsOptions{
		ShowStdout: true,
		ShowStderr: true,
		Tail:       strconv.Itoa(tail),
	})
	if err != nil {
		return "", err
	}
	defer logs.Close()

	// Without a TTY, Docker multiplexes stdout and stderr; merge them in order.
	var buf bytes.Buffer
	if _, err := stdcopy.StdCopy(&buf, &buf, logs); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// find returns the Deployment's container, or runtime.ErrMissing.
func (r *Runtime) find(ctx context.Context, id int64) (container.Summary, error) {
	list, err := r.list(ctx, id)
	if err != nil {
		return container.Summary{}, err
	}
	if len(list) == 0 {
		return container.Summary{}, runtime.ErrMissing
	}
	return list[0], nil
}

// list returns every container (running or not) labelled with the Deployment id.
func (r *Runtime) list(ctx context.Context, id int64) ([]container.Summary, error) {
	res, err := r.cli.ContainerList(ctx, client.ContainerListOptions{
		All:     true,
		Filters: make(client.Filters).Add("label", labelDeployment+"="+strconv.FormatInt(id, 10)),
	})
	if err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}
	return res.Items, nil
}

func envList(env map[string]string) []string {
	out := make([]string, 0, len(env))
	for k, v := range env {
		out = append(out, k+"="+v)
	}
	return out
}
