# Docker host template

Oblak creates every Docker host by cloning one Proxmox template (`OBLAK_PROXMOX_TEMPLATE`, default VM id 9001). This is what the template needs. Nothing in it may be secret or expire: the agent's token and certificate are created per VM, after cloning (ADR-0007).

1. A cloud image (e.g. Ubuntu 24.04) with **cloud-init** and the **QEMU guest agent** (`qemu-guest-agent`, enabled), and the VM option `agent=1`.
2. **Docker** with the Compose plugin, enabled at boot.
3. The **Docker agent**: build it with `make build-agent`, copy `oblak-agent` to `/usr/local/bin/`, and install the unit:
   ```sh
   install -m 0755 oblak-agent /usr/local/bin/
   install -m 0644 deploy/oblak-agent.service /etc/systemd/system/
   systemctl enable oblak-agent
   ```
   Don't start it in the template, or every clone would share one certificate. If you did, remove `/var/lib/oblak-agent` before converting.
4. Clean up so clones start fresh: `cloud-init clean`, an empty `/etc/machine-id`, then shut down and convert the VM to a template.

On a clone's first boot the agent creates `/var/lib/oblak-agent/cert.pem` and waits. Oblak then reads that certificate through the guest agent, writes `/etc/oblak-agent/token`, and from then on talks to the agent on port 7070, trusting only that certificate. The tenant VLAN's firewall should allow port 7070 only from Oblak.

## Trying the agent without a VM

```sh
cd backend
OBLAK_AGENT_RUNTIME=fake OBLAK_AGENT_STATE_DIR=/tmp/oblak-agent \
OBLAK_AGENT_TOKEN_FILE=/tmp/oblak-agent/token go run ./cmd/oblak-agent
echo test-token > /tmp/oblak-agent/token
curl -sk -H 'Authorization: Bearer test-token' https://localhost:7070/v1/health
```

`-k` skips certificate checks for this manual test only; Oblak pins the certificate instead.
