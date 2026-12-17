package pve

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"oblak/internal/proxmox"
)

func (c *Client) vmPath(id proxmox.VMID) string {
	return "/nodes/" + url.PathEscape(c.node) + "/qemu/" + strconv.Itoa(int(id))
}

// task decodes a UPID, or "" when Proxmox finished the change without a task
// (POST …/config and PUT …/resize do that for quick changes).
func (c *Client) task(ctx context.Context, method, path string, params url.Values) (proxmox.TaskID, error) {
	var upid string
	if err := c.do(ctx, method, path, params, &upid, plain); err != nil {
		return "", err
	}
	return proxmox.TaskID(upid), nil
}

func (c *Client) NextID(ctx context.Context) (proxmox.VMID, error) {
	var id num // Proxmox sends it as a string: {"data":"105"}
	if err := c.do(ctx, http.MethodGet, "/cluster/nextid", nil, &id, plain); err != nil {
		return 0, err
	}
	if id < 100 {
		return 0, fmt.Errorf("proxmox: unexpected next VM id %v", float64(id))
	}
	return proxmox.VMID(id), nil
}

func (c *Client) Clone(ctx context.Context, req proxmox.CloneRequest) (proxmox.TaskID, error) {
	if req.NewID < 100 || req.Name == "" {
		return "", fmt.Errorf("%w: clone needs a VM id of at least 100 and a name", proxmox.ErrInvalid)
	}
	p := url.Values{
		"newid": {strconv.Itoa(int(req.NewID))},
		"name":  {req.Name},
		"full":  {"1"}, // never a linked clone: a VM must not depend on its template
	}
	if req.Pool != "" {
		p.Set("pool", req.Pool)
	}
	if req.Storage != "" {
		p.Set("storage", req.Storage)
	}
	return c.task(ctx, http.MethodPost, c.vmPath(req.Template)+"/clone", p)
}

func (c *Client) Configure(ctx context.Context, id proxmox.VMID, cfg proxmox.Config) (proxmox.TaskID, error) {
	if cfg.VLANTag != 0 && cfg.Bridge == "" {
		return "", fmt.Errorf("%w: a VLAN tag needs a bridge", proxmox.ErrInvalid)
	}
	p := url.Values{}
	if cfg.Cores > 0 {
		p.Set("cores", strconv.Itoa(cfg.Cores))
	}
	if cfg.MemoryMB > 0 {
		p.Set("memory", strconv.Itoa(cfg.MemoryMB))
	}
	if cfg.CIUser != "" {
		p.Set("ciuser", cfg.CIUser)
	}
	if len(cfg.SSHKeys) > 0 {
		p.Set("sshkeys", encodeSSHKeys(cfg.SSHKeys))
	}
	if cfg.IPConfig != "" {
		p.Set("ipconfig0", cfg.IPConfig)
	}
	if cfg.Nameserver != "" {
		p.Set("nameserver", cfg.Nameserver)
	}
	if cfg.Agent {
		p.Set("agent", "1")
	}
	if cfg.Bridge != "" {
		current, err := c.vmConfig(ctx, id)
		if err != nil {
			return "", err
		}
		p.Set("net0", withBridge(current["net0"], cfg.Bridge, cfg.VLANTag))
	}
	if len(p) == 0 {
		return "", nil
	}
	return c.task(ctx, http.MethodPost, c.vmPath(id)+"/config", p)
}

// vmConfig returns the VM's configuration as Proxmox stores it.
func (c *Client) vmConfig(ctx context.Context, id proxmox.VMID) (map[string]string, error) {
	var raw map[string]json.RawMessage
	if err := c.do(ctx, http.MethodGet, c.vmPath(id)+"/config", nil, &raw, plain); err != nil {
		return nil, err
	}
	out := make(map[string]string, len(raw))
	for k, v := range raw {
		var s string
		if json.Unmarshal(v, &s) == nil {
			out[k] = s
		} else {
			out[k] = string(v) // numbers stay as written
		}
	}
	return out, nil
}

// withBridge changes net0's bridge and VLAN tag and keeps everything else:
// the model and MAC address ("virtio=BC:24:11:…"), firewall, rate limits.
// Setting net0 replaces the whole value, so leaving those out would give the
// VM a new MAC and drop the firewall flag. tag 0 means untagged.
func withBridge(net0, bridge string, tag int) string {
	var parts []string
	for _, part := range strings.Split(net0, ",") {
		key, _, _ := strings.Cut(part, "=")
		if part == "" || key == "bridge" || key == "tag" {
			continue
		}
		parts = append(parts, part)
	}
	if len(parts) == 0 {
		parts = []string{"virtio"}
	}
	parts = append(parts, "bridge="+bridge)
	if tag > 0 {
		parts = append(parts, "tag="+strconv.Itoa(tag))
	}
	return strings.Join(parts, ",")
}

// encodeSSHKeys encodes keys the way Proxmox expects: one per line, then
// percent-encoded on top of the form encoding, with spaces as %20 (Proxmox
// doesn't decode "+").
func encodeSSHKeys(keys []string) string {
	joined := strings.Join(keys, "\n")
	return strings.ReplaceAll(url.QueryEscape(joined), "+", "%20")
}

func (c *Client) GrowDisk(ctx context.Context, id proxmox.VMID, disk string, addGB int) (proxmox.TaskID, error) {
	if addGB <= 0 || disk == "" {
		return "", fmt.Errorf("%w: a disk can only grow, by at least 1 GB", proxmox.ErrInvalid)
	}
	p := url.Values{"disk": {disk}, "size": {"+" + strconv.Itoa(addGB) + "G"}}
	return c.task(ctx, http.MethodPut, c.vmPath(id)+"/resize", p)
}

func (c *Client) Power(ctx context.Context, id proxmox.VMID, action proxmox.PowerAction) (proxmox.TaskID, error) {
	switch action {
	case proxmox.Start, proxmox.Shutdown, proxmox.Stop, proxmox.Reboot:
	default:
		return "", fmt.Errorf("%w: unknown power action %q", proxmox.ErrInvalid, action)
	}
	return c.task(ctx, http.MethodPost, c.vmPath(id)+"/status/"+string(action), nil)
}

func (c *Client) Delete(ctx context.Context, id proxmox.VMID) (proxmox.TaskID, error) {
	// Proxmox checks this only inside the task; checking first gives callers
	// ErrRunning right away, as the interface promises.
	st, err := c.Status(ctx, id)
	if err != nil {
		return "", err
	}
	if st.State == proxmox.Running {
		return "", fmt.Errorf("%w: VM %d", proxmox.ErrRunning, id)
	}
	p := url.Values{"purge": {"1"}, "destroy-unreferenced-disks": {"1"}}
	return c.task(ctx, http.MethodDelete, c.vmPath(id), p)
}

func (c *Client) TaskStatus(ctx context.Context, task proxmox.TaskID) (proxmox.TaskStatus, error) {
	// A UPID names the node that runs the task: UPID:<node>:<pid>:…
	parts := strings.Split(string(task), ":")
	if len(parts) < 3 || parts[0] != "UPID" || parts[1] == "" {
		return proxmox.TaskStatus{}, fmt.Errorf("%w: not a task id: %q", proxmox.ErrInvalid, task)
	}
	var st struct {
		Status     string `json:"status"`
		ExitStatus string `json:"exitstatus"`
	}
	path := "/nodes/" + url.PathEscape(parts[1]) + "/tasks/" + url.PathEscape(string(task)) + "/status"
	if err := c.do(ctx, http.MethodGet, path, nil, &st, plain); err != nil {
		return proxmox.TaskStatus{}, err
	}
	if st.Status == "running" {
		return proxmox.TaskStatus{Running: true}, nil
	}
	return proxmox.TaskStatus{ExitStatus: st.ExitStatus}, nil
}

const (
	gib = 1 << 30
	mib = 1 << 20
)

func (c *Client) Status(ctx context.Context, id proxmox.VMID) (proxmox.VMStatus, error) {
	var st struct {
		VMID     num    `json:"vmid"`
		Name     string `json:"name"`
		Status   string `json:"status"`
		CPUs     num    `json:"cpus"`
		MaxMem   num    `json:"maxmem"`
		MaxDisk  num    `json:"maxdisk"`
		Uptime   num    `json:"uptime"`
		Lock     string `json:"lock"`
		Template num    `json:"template"`
	}
	if err := c.do(ctx, http.MethodGet, c.vmPath(id)+"/status/current", nil, &st, plain); err != nil {
		return proxmox.VMStatus{}, err
	}
	return proxmox.VMStatus{
		ID:       id,
		Name:     st.Name,
		State:    proxmox.PowerState(st.Status),
		Cores:    int(st.CPUs),
		MemoryMB: int(st.MaxMem / mib),
		DiskGB:   int(math.Round(float64(st.MaxDisk) / gib)),
		Uptime:   time.Duration(st.Uptime) * time.Second,
		Lock:     st.Lock,
		Template: st.Template != 0,
	}, nil
}

func (c *Client) ListVMs(ctx context.Context) ([]proxmox.VMInfo, error) {
	var res []struct {
		Type     string `json:"type"`
		Node     string `json:"node"`
		VMID     num    `json:"vmid"`
		Name     string `json:"name"`
		Status   string `json:"status"`
		Pool     string `json:"pool"`
		Template num    `json:"template"`
	}
	if err := c.do(ctx, http.MethodGet, "/cluster/resources", url.Values{"type": {"vm"}}, &res, plain); err != nil {
		return nil, err
	}
	vms := make([]proxmox.VMInfo, 0, len(res))
	for _, r := range res {
		// type=vm also returns containers, and a cluster has other nodes.
		if r.Type != "qemu" || r.Node != c.node {
			continue
		}
		vms = append(vms, proxmox.VMInfo{
			ID:       proxmox.VMID(r.VMID),
			Name:     r.Name,
			State:    proxmox.PowerState(r.Status),
			Pool:     r.Pool,
			Template: r.Template != 0,
		})
	}
	return vms, nil
}

func (c *Client) Metrics(ctx context.Context, id proxmox.VMID, tf proxmox.Timeframe) ([]proxmox.MetricPoint, error) {
	switch tf {
	case proxmox.Hour, proxmox.Day, proxmox.Week:
	default:
		return nil, fmt.Errorf("%w: unknown timeframe %q", proxmox.ErrInvalid, tf)
	}
	var rows []struct {
		Time   num  `json:"time"`
		CPU    *num `json:"cpu"`
		Mem    num  `json:"mem"`
		MaxMem num  `json:"maxmem"`
		NetIn  num  `json:"netin"`
		NetOut num  `json:"netout"`
	}
	p := url.Values{"timeframe": {string(tf)}, "cf": {"AVERAGE"}}
	if err := c.do(ctx, http.MethodGet, c.vmPath(id)+"/rrddata", p, &rows, plain); err != nil {
		return nil, err
	}
	points := make([]proxmox.MetricPoint, 0, len(rows))
	for _, r := range rows {
		// Rows from while the VM was off have a time but no values.
		if r.CPU == nil || r.Time == 0 {
			continue
		}
		points = append(points, proxmox.MetricPoint{
			Time:       time.Unix(int64(r.Time), 0),
			CPU:        float64(*r.CPU),
			MemUsed:    uint64(r.Mem),
			MemTotal:   uint64(r.MaxMem),
			NetInRate:  float64(r.NetIn),
			NetOutRate: float64(r.NetOut),
		})
	}
	return points, nil
}
