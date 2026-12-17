package hosts

import (
	"net/netip"
	"testing"

	"oblak/internal/proxmox"
)

func TestTenantAddress(t *testing.T) {
	iface := func(name string, addrs ...string) proxmox.NetInterface {
		i := proxmox.NetInterface{Name: name}
		for _, a := range addrs {
			i.Addresses = append(i.Addresses, netip.MustParsePrefix(a))
		}
		return i
	}
	cases := []struct {
		name   string
		ifaces []proxmox.NetInterface
		want   string
	}{
		{"real host after a reboot", []proxmox.NetInterface{
			iface("lo", "127.0.0.1/8", "::1/128"),
			iface("docker0", "172.17.0.1/16"),
			iface("br-3f2a9c", "172.18.0.1/16"),
			iface("veth12ab", "169.254.10.2/16"),
			iface("ens18", "fe80::be24:11ff:fe12:3456/64", "10.20.0.15/24"),
		}, "10.20.0.15"},
		{"only IPv6 so far", []proxmox.NetInterface{
			iface("lo", "127.0.0.1/8"),
			iface("ens18", "fe80::1/64"),
		}, ""},
		{"only Docker's bridge", []proxmox.NetInterface{
			iface("docker0", "172.17.0.1/16"),
		}, ""},
		{"link-local while DHCP is still trying", []proxmox.NetInterface{
			iface("eth0", "169.254.3.4/16"),
		}, ""},
	}
	for _, c := range cases {
		got, ok := tenantAddress(c.ifaces)
		if got != c.want || ok != (c.want != "") {
			t.Errorf("%s: got %q, %v; want %q", c.name, got, ok, c.want)
		}
	}
}
