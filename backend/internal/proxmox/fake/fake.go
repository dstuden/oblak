// Package fake is an in-memory Proxmox client: no VM really exists. It powers
// UI development, tests, and demos on machines that can't reach Proxmox.
//
// It imitates the behaviour Oblak depends on, not the whole API:
//   - every change runs as a task that takes TaskDelay to finish, and the VM
//     is locked until it does;
//   - a started VM's guest agent answers only after BootDelay;
//   - cloud-init settings apply on the next boot, not to a running VM;
//   - a failed clone leaves no VM behind, as in Proxmox.
//
// Clones of the Docker host template get their own Docker agent certificate
// on first boot, so provisioning can record it as it would on real VMs.
//
// Demo and test tricks, by the name given to Clone:
//   - "fail" in the name: the clone task fails.
//   - "noagent" in the name: the guest agent never answers.
//   - "nodhcp" in the name: the VM never gets an IPv4 address.
package fake

import (
	"context"
	"fmt"
	"math"
	"net/netip"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"oblak/internal/agentapi"
	"oblak/internal/proxmox"
)

// The templates New creates, matching the ones Oblak provisions from.
const (
	TemplateUbuntu proxmox.VMID = 9000 // plain VM
	TemplateDocker proxmox.VMID = 9001 // Docker host with the Oblak agent
	TemplateK3s    proxmox.VMID = 9002 // single-node k3s cluster
)

// KubeconfigPath is where k3s writes its kubeconfig. The k3s template's clones
// have a file there after their first boot, pointing at 127.0.0.1 as the real
// one does.
const KubeconfigPath = "/etc/rancher/k3s/k3s.yaml"

// maxWriteBytes is the largest file the guest agent's file-write accepts.
const maxWriteBytes = 60 << 10

// Template describes a template for AddTemplate.
type Template struct {
	ID       proxmox.VMID
	Name     string
	Cores    int
	MemoryMB int
	DiskGB   int
	// BootFiles appear in a clone's filesystem on its first boot.
	BootFiles map[string]string
	// DockerAgent says clones run Oblak's Docker agent: on its first boot each
	// clone gets its own agent certificate at agentapi.CertPath, as a real
	// clone would when the agent starts (ADR-0007).
	DockerAgent bool
}

// Client is the fake Proxmox client. The zero value is not usable; call New.
type Client struct {
	// TaskDelay is how long every task runs. Tests set it to 0.
	TaskDelay time.Duration
	// BootDelay is how long after starting a VM its guest agent answers.
	BootDelay time.Duration
	// Now is the clock. Tests replace it to control time.
	Now func() time.Time

	mu      sync.Mutex
	vms     map[proxmox.VMID]*vm
	tasks   map[proxmox.TaskID]*task
	pending []*task // started, not yet finished, in start order
	seq     int
}

type vm struct {
	id       proxmox.VMID
	name     string
	pool     string
	template bool

	cores, memoryMB, diskGB int
	ciUser, ipConfig        string
	nameserver, bridge      string
	sshKeys                 []string
	vlanTag                 int
	agent, noAgent          bool
	noDHCP                  bool
	dockerAgent             bool

	state     proxmox.PowerState
	startedAt time.Time
	activeIP  netip.Prefix // what cloud-init applied at the last boot
	lock      string

	bootFiles map[string]string
	booted    bool // has completed a first boot
	files     map[string][]byte
	dirs      map[string]bool // directories created at first boot
}

// baseDirs exist in every VM. Any other directory exists only once something
// in the VM creates it: file-write, like the real guest agent, can't.
var baseDirs = map[string]bool{"/": true, "/etc": true, "/tmp": true, "/root": true, "/home": true, "/var": true, "/var/lib": true, "/run": true}

func (v *vm) dirExists(dir string) bool {
	return baseDirs[dir] || v.dirs[dir]
}

type task struct {
	id     proxmox.TaskID
	vmid   proxmox.VMID
	doneAt time.Time
	fail   string // exit status if the task fails; "" means it succeeds
	// finish runs once when the task ends, with the client's lock held.
	finish func(at time.Time, ok bool)
	ended  bool
}

var _ proxmox.Client = (*Client)(nil)

// New returns a fake with the three Oblak templates and realistic delays.
func New() *Client {
	c := &Client{
		TaskDelay: 2 * time.Second,
		BootDelay: 15 * time.Second,
		Now:       time.Now,
		vms:       map[proxmox.VMID]*vm{},
		tasks:     map[proxmox.TaskID]*task{},
	}
	c.AddTemplate(Template{ID: TemplateUbuntu, Name: "tpl-ubuntu-24.04", Cores: 1, MemoryMB: 1024, DiskGB: 10})
	c.AddTemplate(Template{ID: TemplateDocker, Name: "tpl-docker-host", Cores: 1, MemoryMB: 1024, DiskGB: 20, DockerAgent: true})
	c.AddTemplate(Template{
		ID: TemplateK3s, Name: "tpl-k3s", Cores: 2, MemoryMB: 2048, DiskGB: 20,
		BootFiles: map[string]string{KubeconfigPath: fakeKubeconfig},
	})
	return c
}

// AddTemplate adds a template. Templates are stopped and have the guest agent enabled.
func (c *Client) AddTemplate(t Template) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.vms[t.ID] = &vm{
		id: t.ID, name: t.Name, template: true,
		cores: t.Cores, memoryMB: t.MemoryMB, diskGB: t.DiskGB,
		agent: true, state: proxmox.Stopped, dockerAgent: t.DockerAgent,
		bootFiles: t.BootFiles, files: map[string][]byte{},
	}
}

func (c *Client) NextID(ctx context.Context) (proxmox.VMID, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.settle()
	for id := proxmox.VMID(100); ; id++ {
		if _, taken := c.vms[id]; !taken {
			return id, nil
		}
	}
}

func (c *Client) Clone(ctx context.Context, req proxmox.CloneRequest) (proxmox.TaskID, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.settle()

	tpl, ok := c.vms[req.Template]
	switch {
	case !ok:
		return "", fmt.Errorf("template %d: %w", req.Template, proxmox.ErrNotFound)
	case !tpl.template:
		return "", fmt.Errorf("%d is not a template: %w", req.Template, proxmox.ErrInvalid)
	case req.NewID < 100:
		return "", fmt.Errorf("VM id %d is below 100: %w", req.NewID, proxmox.ErrInvalid)
	case req.Name == "":
		return "", fmt.Errorf("name is required: %w", proxmox.ErrInvalid)
	}
	if _, taken := c.vms[req.NewID]; taken {
		return "", fmt.Errorf("VM %d: %w", req.NewID, proxmox.ErrConflict)
	}

	v := &vm{
		id: req.NewID, name: req.Name, pool: req.Pool,
		cores: tpl.cores, memoryMB: tpl.memoryMB, diskGB: tpl.diskGB,
		agent: tpl.agent, noAgent: strings.Contains(req.Name, "noagent"), dockerAgent: tpl.dockerAgent,
		noDHCP: strings.Contains(req.Name, "nodhcp"),
		state:  proxmox.Stopped, bootFiles: tpl.bootFiles, files: map[string][]byte{},
	}
	c.vms[v.id] = v

	fail := ""
	if strings.Contains(req.Name, "fail") {
		fail = "clone failed: simulated storage error"
	}
	return c.startTask(v, "clone", "qmclone", fail, func(at time.Time, ok bool) {
		if !ok {
			delete(c.vms, v.id) // Proxmox cleans up a failed clone
		}
	}), nil
}

func (c *Client) Configure(ctx context.Context, id proxmox.VMID, cfg proxmox.Config) (proxmox.TaskID, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.settle()

	v, err := c.unlocked(id)
	if err != nil {
		return "", err
	}
	if cfg.VLANTag != 0 && cfg.Bridge == "" {
		return "", fmt.Errorf("VLANTag needs Bridge: %w", proxmox.ErrInvalid)
	}
	if cfg.VLANTag < 0 || cfg.VLANTag > 4094 {
		return "", fmt.Errorf("VLAN tag %d out of range: %w", cfg.VLANTag, proxmox.ErrInvalid)
	}
	if cfg.IPConfig != "" {
		if _, err := parseIPConfig(cfg.IPConfig); err != nil {
			return "", err
		}
	}

	return c.startTask(v, "config", "qmconfig", "", func(at time.Time, ok bool) {
		if cfg.Cores > 0 {
			v.cores = cfg.Cores
		}
		if cfg.MemoryMB > 0 {
			v.memoryMB = cfg.MemoryMB
		}
		if cfg.CIUser != "" {
			v.ciUser = cfg.CIUser
		}
		if cfg.SSHKeys != nil {
			v.sshKeys = append([]string(nil), cfg.SSHKeys...)
		}
		if cfg.IPConfig != "" {
			v.ipConfig = cfg.IPConfig
		}
		if cfg.Nameserver != "" {
			v.nameserver = cfg.Nameserver
		}
		if cfg.Bridge != "" {
			v.bridge, v.vlanTag = cfg.Bridge, cfg.VLANTag
		}
		if cfg.Agent {
			v.agent = true
		}
	}), nil
}

func (c *Client) GrowDisk(ctx context.Context, id proxmox.VMID, disk string, addGB int) (proxmox.TaskID, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.settle()

	v, err := c.unlocked(id)
	if err != nil {
		return "", err
	}
	if disk != "scsi0" {
		return "", fmt.Errorf("the fake VM has only scsi0, not %q: %w", disk, proxmox.ErrInvalid)
	}
	if addGB <= 0 {
		return "", fmt.Errorf("disks only grow, got %d GB: %w", addGB, proxmox.ErrInvalid)
	}
	return c.startTask(v, "", "resize", "", func(at time.Time, ok bool) {
		v.diskGB += addGB
	}), nil
}

func (c *Client) Power(ctx context.Context, id proxmox.VMID, action proxmox.PowerAction) (proxmox.TaskID, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.settle()

	v, err := c.unlocked(id)
	if err != nil {
		return "", err
	}
	if v.template {
		return "", fmt.Errorf("can't power a template: %w", proxmox.ErrInvalid)
	}

	running := v.state == proxmox.Running
	switch action {
	case proxmox.Start:
		fail := ""
		if running {
			fail = fmt.Sprintf("VM %d already running", id)
		}
		return c.startTask(v, "", "qmstart", fail, func(at time.Time, ok bool) {
			c.boot(v, at)
		}), nil
	case proxmox.Shutdown, proxmox.Reboot:
		fail := ""
		if !running {
			fail = fmt.Sprintf("VM %d not running", id)
		}
		kind := "qmshutdown"
		if action == proxmox.Reboot {
			kind = "qmreboot"
		}
		return c.startTask(v, "", kind, fail, func(at time.Time, ok bool) {
			if action == proxmox.Reboot {
				c.boot(v, at)
			} else {
				v.state = proxmox.Stopped
			}
		}), nil
	case proxmox.Stop:
		// Stopping a stopped VM succeeds and changes nothing.
		return c.startTask(v, "", "qmstop", "", func(at time.Time, ok bool) {
			v.state = proxmox.Stopped
		}), nil
	default:
		return "", fmt.Errorf("unknown power action %q: %w", action, proxmox.ErrInvalid)
	}
}

func (c *Client) Delete(ctx context.Context, id proxmox.VMID) (proxmox.TaskID, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.settle()

	v, err := c.unlocked(id)
	if err != nil {
		return "", err
	}
	if v.state == proxmox.Running {
		return "", fmt.Errorf("VM %d: %w", id, proxmox.ErrRunning)
	}
	return c.startTask(v, "destroyed", "qmdestroy", "", func(at time.Time, ok bool) {
		delete(c.vms, v.id)
	}), nil
}

func (c *Client) TaskStatus(ctx context.Context, id proxmox.TaskID) (proxmox.TaskStatus, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.settle()

	t, ok := c.tasks[id]
	switch {
	case !ok:
		return proxmox.TaskStatus{}, fmt.Errorf("task %s: %w", id, proxmox.ErrNotFound)
	case !t.ended:
		return proxmox.TaskStatus{Running: true}, nil
	case t.fail != "":
		return proxmox.TaskStatus{ExitStatus: t.fail}, nil
	default:
		return proxmox.TaskStatus{ExitStatus: "OK"}, nil
	}
}

func (c *Client) Status(ctx context.Context, id proxmox.VMID) (proxmox.VMStatus, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.settle()

	v, err := c.find(id)
	if err != nil {
		return proxmox.VMStatus{}, err
	}
	st := proxmox.VMStatus{
		ID: v.id, Name: v.name, State: v.state,
		Cores: v.cores, MemoryMB: v.memoryMB, DiskGB: v.diskGB,
		Lock: v.lock, Template: v.template,
	}
	if v.state == proxmox.Running {
		st.Uptime = c.Now().Sub(v.startedAt)
	}
	return st, nil
}

func (c *Client) ListVMs(ctx context.Context) ([]proxmox.VMInfo, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.settle()

	list := make([]proxmox.VMInfo, 0, len(c.vms))
	for _, v := range c.vms {
		list = append(list, proxmox.VMInfo{ID: v.id, Name: v.name, State: v.state, Pool: v.pool, Template: v.template})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	return list, nil
}

// Metrics returns 60 samples ending now. Values follow a smooth curve, the
// same for the same VM and time, so screenshots and tests are repeatable.
// A stopped VM reports zero usage.
func (c *Client) Metrics(ctx context.Context, id proxmox.VMID, tf proxmox.Timeframe) ([]proxmox.MetricPoint, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.settle()

	v, err := c.find(id)
	if err != nil {
		return nil, err
	}
	var step time.Duration
	switch tf {
	case proxmox.Hour:
		step = time.Minute
	case proxmox.Day:
		step = 24 * time.Minute
	case proxmox.Week:
		step = 168 * time.Minute
	default:
		return nil, fmt.Errorf("unknown timeframe %q: %w", tf, proxmox.ErrInvalid)
	}

	const samples = 60
	total := uint64(v.memoryMB) << 20
	end := c.Now().Truncate(step)
	points := make([]proxmox.MetricPoint, samples)
	for i := range points {
		at := end.Add(-time.Duration(samples-1-i) * step)
		p := proxmox.MetricPoint{Time: at, MemTotal: total}
		if v.state == proxmox.Running {
			wave := math.Sin(float64(at.Unix())/900 + float64(v.id)) // -1..1
			p.CPU = 0.15 + 0.1*wave
			p.MemUsed = uint64(float64(total) * (0.45 + 0.05*wave))
			p.NetInRate = 20_000 + 15_000*wave
			p.NetOutRate = 8_000 + 6_000*wave
		}
		points[i] = p
	}
	return points, nil
}

func (c *Client) AgentPing(ctx context.Context, id proxmox.VMID) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.settle()
	_, err := c.agentReady(id)
	return err
}

func (c *Client) AgentInterfaces(ctx context.Context, id proxmox.VMID) ([]proxmox.NetInterface, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.settle()

	v, err := c.agentReady(id)
	if err != nil {
		return nil, err
	}
	ifaces := []proxmox.NetInterface{
		{Name: "lo", MAC: "00:00:00:00:00:00", Addresses: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/8")}},
	}
	if v.dockerAgent {
		// Docker's bridge has an address too. Listed before eth0 so callers
		// can't get away with taking the first non-loopback address.
		ifaces = append(ifaces, proxmox.NetInterface{Name: "docker0", MAC: "02:42:AC:11:00:01", Addresses: []netip.Prefix{netip.MustParsePrefix("172.17.0.1/16")}})
	}
	// BC:24:11 is the prefix Proxmox uses for generated MAC addresses.
	eth0 := proxmox.NetInterface{Name: "eth0", MAC: fmt.Sprintf("BC:24:11:00:%02X:%02X", int(v.id)>>8&0xff, int(v.id)&0xff)}
	if !v.noDHCP {
		eth0.Addresses = []netip.Prefix{v.activeIP}
	}
	return append(ifaces, eth0), nil
}

func (c *Client) AgentWriteFile(ctx context.Context, id proxmox.VMID, p string, content []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.settle()

	v, err := c.agentReady(id)
	if err != nil {
		return err
	}
	if !path.IsAbs(p) {
		return fmt.Errorf("path %q must be absolute: %w", p, proxmox.ErrInvalid)
	}
	if len(content) > maxWriteBytes {
		return fmt.Errorf("file-write takes at most %d bytes: %w", maxWriteBytes, proxmox.ErrInvalid)
	}
	clean := path.Clean(p)
	if !v.dirExists(path.Dir(clean)) {
		// The real guest agent: "failed to open file … No such file or directory".
		return fmt.Errorf("%s: its directory doesn't exist, and file-write can't create one: %w", p, proxmox.ErrFileNotFound)
	}
	v.files[clean] = append([]byte(nil), content...)
	return nil
}

func (c *Client) AgentReadFile(ctx context.Context, id proxmox.VMID, p string) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.settle()

	v, err := c.agentReady(id)
	if err != nil {
		return nil, err
	}
	b, ok := v.files[path.Clean(p)]
	if !ok {
		return nil, fmt.Errorf("%s: %w", p, proxmox.ErrFileNotFound)
	}
	return append([]byte(nil), b...), nil
}

// Crash stops a VM as if it lost power, without a task. For tests and demos
// of a VM that stopped outside Oblak.
func (c *Client) Crash(id proxmox.VMID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if v, ok := c.vms[id]; ok && !v.template {
		v.state = proxmox.Stopped
	}
}

// DeleteOutside removes a VM as if someone deleted it in the Proxmox UI. For
// testing the drift check.
func (c *Client) DeleteOutside(id proxmox.VMID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.vms, id)
}

// startTask registers a task of the given kind ("qmclone", "qmstart", ...) on
// v. The VM stays locked until the task ends, under the name lock, or under
// kind when lock is "". Call with c.mu held.
func (c *Client) startTask(v *vm, lock, kind, fail string, finish func(at time.Time, ok bool)) proxmox.TaskID {
	c.seq++
	now := c.Now()
	id := proxmox.TaskID(fmt.Sprintf("UPID:fake:%08X:%08X:%s:%d:oblak@pve!fake:", c.seq, now.Unix(), kind, v.id))
	v.lock = lock
	if v.lock == "" {
		v.lock = kind
	}
	t := &task{id: id, vmid: v.id, doneAt: now.Add(c.TaskDelay), fail: fail, finish: finish}
	c.tasks[id] = t
	c.pending = append(c.pending, t)
	c.settle() // a zero TaskDelay finishes at once
	return id
}

// settle ends every task whose time has come, in the order they started.
// Every method calls it first, so the fake's state always matches the clock.
func (c *Client) settle() {
	now := c.Now()
	keep := c.pending[:0]
	for _, t := range c.pending {
		if now.Before(t.doneAt) {
			keep = append(keep, t)
			continue
		}
		t.ended = true
		if v, ok := c.vms[t.vmid]; ok {
			v.lock = ""
			t.finish(t.doneAt, t.fail == "")
		}
	}
	c.pending = keep
}

// boot starts v at the given time, applying cloud-init and first-boot files.
func (c *Client) boot(v *vm, at time.Time) {
	v.state = proxmox.Running
	v.startedAt = at
	ip, _ := parseIPConfig(v.ipConfig) // validated by Configure
	if !ip.IsValid() {
		// DHCP: a stable address derived from the VM id.
		ip = netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 99, byte(int(v.id) >> 8), byte(v.id)}), 24)
	}
	v.activeIP = ip
	if !v.booted {
		v.booted = true
		if v.dirs == nil {
			v.dirs = map[string]bool{}
		}
		for p, content := range v.bootFiles {
			v.files[p] = []byte(content)
			v.dirs[path.Dir(p)] = true
		}
		if v.dockerAgent {
			// What the agent's systemd unit creates before the agent runs:
			// StateDirectory= and ConfigurationDirectory= (deploy/).
			v.dirs[agentapi.StateDir] = true
			v.dirs[path.Dir(agentapi.TokenPath)] = true
			// Generating a key can't realistically fail; if it did, the
			// certificate is missing and provisioning reports that.
			if certPEM, _, err := agentapi.NewSelfSignedCert(); err == nil {
				v.files[agentapi.CertPath] = certPEM
			}
		}
	}
}

// agentReady returns v if its guest agent answers now. Call with c.mu held.
func (c *Client) agentReady(id proxmox.VMID) (*vm, error) {
	v, err := c.find(id)
	if err != nil {
		return nil, err
	}
	if v.state != proxmox.Running || !v.agent || v.noAgent || c.Now().Before(v.startedAt.Add(c.BootDelay)) {
		return nil, fmt.Errorf("VM %d: %w", id, proxmox.ErrAgentNotRunning)
	}
	return v, nil
}

func (c *Client) find(id proxmox.VMID) (*vm, error) {
	v, ok := c.vms[id]
	if !ok {
		return nil, fmt.Errorf("VM %d: %w", id, proxmox.ErrNotFound)
	}
	return v, nil
}

func (c *Client) unlocked(id proxmox.VMID) (*vm, error) {
	v, err := c.find(id)
	if err != nil {
		return nil, err
	}
	if v.lock != "" {
		return nil, fmt.Errorf("VM %d is locked (%s): %w", id, v.lock, proxmox.ErrLocked)
	}
	return v, nil
}

// parseIPConfig reads the address from an ipconfig0 value. It returns an
// invalid prefix for "ip=dhcp" or an empty value.
func parseIPConfig(s string) (netip.Prefix, error) {
	for _, part := range strings.Split(s, ",") {
		key, val, _ := strings.Cut(part, "=")
		if key != "ip" || val == "dhcp" {
			continue
		}
		p, err := netip.ParsePrefix(val)
		if err != nil || !p.Addr().Is4() {
			return netip.Prefix{}, fmt.Errorf("ipconfig %q: want ip=<IPv4>/<bits> or ip=dhcp: %w", s, proxmox.ErrInvalid)
		}
		return p, nil
	}
	return netip.Prefix{}, nil
}

const fakeKubeconfig = `apiVersion: v1
kind: Config
clusters:
- cluster:
    certificate-authority-data: RkFLRS1DQQ==
    server: https://127.0.0.1:6443
  name: default
contexts:
- context:
    cluster: default
    user: default
  name: default
current-context: default
users:
- user:
    client-certificate-data: RkFLRS1DRVJU
    client-key-data: RkFLRS1LRVk=
  name: default
`
