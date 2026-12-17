package pve

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"path"

	"oblak/internal/proxmox"
)

// maxWriteFile is Proxmox's limit for file-write content (60 KiB, before
// base64). Oblak writes a token, so this is far more than enough.
const maxWriteFile = 60 << 10

func (c *Client) AgentPing(ctx context.Context, id proxmox.VMID) error {
	return c.do(ctx, http.MethodPost, c.vmPath(id)+"/agent/ping", nil, nil, agent)
}

func (c *Client) AgentInterfaces(ctx context.Context, id proxmox.VMID) ([]proxmox.NetInterface, error) {
	var res struct {
		Result []struct {
			Name        string `json:"name"`
			MAC         string `json:"hardware-address"`
			IPAddresses []struct {
				Address string `json:"ip-address"`
				Prefix  int    `json:"prefix"`
			} `json:"ip-addresses"`
		} `json:"result"`
	}
	if err := c.do(ctx, http.MethodGet, c.vmPath(id)+"/agent/network-get-interfaces", nil, &res, agent); err != nil {
		return nil, err
	}
	ifaces := make([]proxmox.NetInterface, 0, len(res.Result))
	for _, r := range res.Result {
		iface := proxmox.NetInterface{Name: r.Name, MAC: r.MAC}
		for _, a := range r.IPAddresses {
			addr, err := netip.ParseAddr(a.Address)
			if err != nil {
				continue
			}
			// The host part stays: this is "10.20.0.15/24", not "10.20.0.0/24".
			pfx := netip.PrefixFrom(addr.WithZone(""), a.Prefix)
			if !pfx.IsValid() {
				continue
			}
			iface.Addresses = append(iface.Addresses, pfx)
		}
		ifaces = append(ifaces, iface)
	}
	return ifaces, nil
}

func (c *Client) AgentWriteFile(ctx context.Context, id proxmox.VMID, p string, content []byte) error {
	if !path.IsAbs(p) {
		return fmt.Errorf("%w: %q is not an absolute path", proxmox.ErrInvalid, p)
	}
	if len(content) > maxWriteFile {
		return fmt.Errorf("%w: file-write takes at most %d bytes", proxmox.ErrInvalid, maxWriteFile)
	}
	// encode=0: the content is already base64, so any bytes survive the trip.
	params := url.Values{
		"file":    {p},
		"content": {base64.StdEncoding.EncodeToString(content)},
		"encode":  {"0"},
	}
	return c.do(ctx, http.MethodPost, c.vmPath(id)+"/agent/file-write", params, nil, agent)
}

func (c *Client) AgentReadFile(ctx context.Context, id proxmox.VMID, p string) ([]byte, error) {
	if !path.IsAbs(p) {
		return nil, fmt.Errorf("%w: %q is not an absolute path", proxmox.ErrInvalid, p)
	}
	var res struct {
		Content   string `json:"content"`
		Truncated num    `json:"truncated"`
	}
	if err := c.do(ctx, http.MethodGet, c.vmPath(id)+"/agent/file-read", url.Values{"file": {p}}, &res, agent); err != nil {
		return nil, err
	}
	if res.Truncated != 0 {
		return nil, fmt.Errorf("proxmox: %s is larger than file-read returns (16 MiB)", p)
	}
	return []byte(res.Content), nil
}
