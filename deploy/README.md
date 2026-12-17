# Docker host template

Oblak creates every Docker host by cloning one Proxmox template (`OBLAK_PROXMOX_TEMPLATE`, default VM id 9001). This is what the template needs. Nothing in it may be secret or expire: the agent's token and certificate are created per VM, after cloning (ADR-0007).

1. A cloud image (e.g. Ubuntu 24.04 or 26.04) with **cloud-init** and the **QEMU guest agent**, and the VM option `agent=1`. Its disk is **`scsi0`**, at most 20 GB (the smallest plan; Oblak only grows disks, and cloud-init grows the filesystem on boot), and it has a **cloud-init drive**: Oblak sets `ipconfig0=ip=dhcp`, so the tenant network needs DHCP.
2. **CPU type `x86-64-v3`** (or `host`). Ubuntu 26.04 uses AVX from its very first program; on the older `x86-64-v2-AES` the kernel panics with "Attempted to kill init! exitcode=0x00000004" (SIGILL).
3. **Docker**, enabled at boot.
4. The **Docker agent** (`make build-agent`) in `/usr/local/bin/` and its unit `deploy/oblak-agent.service`, enabled. The unit creates `/var/lib/oblak-agent` and `/etc/oblak-agent` on first start; Oblak writes the token into the second one, and the guest agent can't create directories itself.
5. **Never booted**, or cleaned up afterwards: no `/etc/machine-id`, no SSH host keys, no `/var/lib/oblak-agent`. Otherwise clones share them, and pinning can't tell Docker hosts apart.

### Building it without booting it

`virt-customize` (package `libguestfs-tools`, on the Proxmox host) changes the image file directly, so the image is never started and needs no cleanup:

```sh
wget https://cloud-images.ubuntu.com/noble/current/noble-server-cloudimg-amd64.img
qemu-img create -f qcow2 oblak-docker.qcow2 8G                 # the cloud image has ~160 MB free
virt-resize --expand /dev/sda1 noble-server-cloudimg-amd64.img oblak-docker.qcow2

virt-customize -a oblak-docker.qcow2 \
  --install qemu-guest-agent \
  --run install-docker.sh \
  --copy-in oblak-agent:/usr/local/bin \
  --copy-in oblak-agent.service:/etc/systemd/system \
  --run-command 'chmod +x /usr/local/bin/oblak-agent && systemctl enable docker oblak-agent' \
  --truncate /etc/machine-id
```

`deploy/install-docker.sh` follows Docker's apt-repository instructions, written to run unattended (`apt-get -y`, no `sudo`, `set -eu`). Then create a VM with the CPU type above, import the image as `scsi0`, add a cloud-init drive, set `agent=1`, and convert it to a template without starting it.

On a clone's first boot the agent creates `/var/lib/oblak-agent/cert.pem` and waits. Oblak then reads that certificate through the guest agent, writes `/etc/oblak-agent/token`, and from then on talks to the agent on port 7070, trusting only that certificate. The tenant VLAN's firewall should allow port 7070 only from Oblak.

### Checking the template by hand

Clone it twice, start both clones, and run for each:

```sh
qm agent <vmid> ping
qm agent <vmid> network-get-interfaces    # an IPv4 address from DHCP?
pvesh get /nodes/<node>/qemu/<vmid>/agent/file-read --file /var/lib/oblak-agent/cert.pem
```

The two clones must show **different** certificates. These are exactly the calls Oblak makes, so if they work, provisioning will. Delete the clones afterwards.

## API token for Oblak

Oblak uses an API token with privilege separation on. Proxmox then gives the token only the permissions that **both** the token and its user have, so every role below is granted to both. The user has no password, so the token stays the only way in (ADR-0009).

```sh
pveum user add oblak@pve --comment "Oblak panel"
pveum user token add oblak@pve backend --privsep 1     # shows the secret once

pveum role add OblakVM --privs "VM.Allocate VM.Clone VM.Audit VM.PowerMgmt \
  VM.Config.CPU VM.Config.Memory VM.Config.Disk VM.Config.Network VM.Config.Cloudinit VM.Config.Options \
  VM.GuestAgent.Audit VM.GuestAgent.FileRead VM.GuestAgent.FileWrite"
pveum role add OblakTemplate --privs "VM.Clone VM.Audit"
pveum role add OblakStorage --privs "Datastore.AllocateSpace Datastore.Audit"
pveum role add OblakNet --privs "SDN.Use"

pveum pool add oblak --comment "VMs created by Oblak"
who='--users oblak@pve --tokens oblak@pve!backend'   # single quotes: "!" would trigger bash history
pveum acl modify /pool/oblak                   $who --roles OblakVM
pveum acl modify /vms/9001                     $who --roles OblakTemplate
pveum acl modify /storage/local-lvm            $who --roles OblakStorage
pveum acl modify /sdn/zones/localnetwork/vmbr1 $who --roles OblakNet

# what the token can really do, e.g. on the template:
pveum user token permissions oblak@pve backend --path /vms/9001
```

Use your own template id, storage and bridge. The template stays out of the pool, so the token can clone it but not change it. On Proxmox VE 8, replace the three `VM.GuestAgent.*` privileges with `VM.Monitor` (VE 9 split it up).

Put the token, the node, and (only if Proxmox still has its self-signed certificate) the certificate's fingerprint (Node → System → Certificates → `pve-ssl.pem`) into `proxmox.env` (see `proxmox.env.example` in the repository root). Oblak checks all of them at startup and stops with a message naming what's wrong.

## Trying the agent without a VM

```sh
cd backend
OBLAK_AGENT_RUNTIME=fake OBLAK_AGENT_STATE_DIR=/tmp/oblak-agent \
OBLAK_AGENT_TOKEN_FILE=/tmp/oblak-agent/token go run ./cmd/oblak-agent
echo test-token > /tmp/oblak-agent/token
curl -sk -H 'Authorization: Bearer test-token' https://localhost:7070/v1/health
```

`-k` skips certificate checks for this manual test only; Oblak pins the certificate instead.
