# Oblak is local-only

_For Deployments on Docker hosts, superseded by [ADR-0008](0008-deployments-run-on-docker-hosts.md): they are published on the host VM's own network. Oblak's own machine and local Deployments stay local-only._

The panel listens on `127.0.0.1:8080` by default, and Deployments' ports are always published on `127.0.0.1`. Nothing is reachable from other machines. Oblak is a single-machine demo with open registration, plain HTTP, a default `admin`/`admin` password and arbitrary user-chosen images. Exposed on a shared network, it would let anyone run code inside that network. There is no need to expose it, so we don't.

## Consequences

- Don't "fix" the port binding to `0.0.0.0`: **Docker writes its own iptables rules, so a host firewall (e.g. ufw) does not protect published container ports.** Loopback binding is the only thing keeping Deployments private.
- The Vite dev proxy targets `127.0.0.1`, not `localhost`, because Node may resolve `localhost` to IPv6 `::1`.
- `OBLAK_ADDR` can still be changed, but nothing about the panel (HTTPS, registration, Admin password) is hardened for that.
