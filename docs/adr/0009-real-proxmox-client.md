# The real Proxmox client: API token, pinned certificate, encrypted agent tokens

`proxmox/pve` implements `proxmox.Client` (ADR-0005) over the Proxmox VE HTTP API. It is selected with `OBLAK_PROXMOX=pve`; the fake stays the default for development and demos.

**Authentication** is an API token (`oblak@pve!backend`) with privilege separation on. Its effective permissions are those granted to both the token and its user, so both get the same roles; the user has no password, so the token is the only way in. The roles are a custom role on the pool Oblak's VMs live in, `VM.Clone` and `VM.Audit` on the template alone, disk space on one storage and `SDN.Use` on one bridge (`deploy/README.md` lists them). The token can't touch any VM outside the pool.

**TLS**: Proxmox's certificate is signed by the cluster's own CA, so system verification fails. Oblak pins the certificate's SHA-256 fingerprint (`OBLAK_PROXMOX_FINGERPRINT`, as shown under Node → System → Certificates), the same approach as with the Docker agents (ADR-0007). An empty fingerprint means normal verification, for a Proxmox with a public (e.g. ACME) certificate.

**Startup check**: before Oblak starts serving, it confirms the token is accepted and the template exists and is a template. A wrong setting stops Oblak with a message that names it, instead of failing the first Docker host minutes later.

**Agent tokens are encrypted at rest** with AES-256-GCM (`internal/secret`). The key comes from `OBLAK_SECRET_KEY` or a key file next to the database, created on the first start. Tokens stored as plain text before this are encrypted the next time Oblak opens the database.

## Considered Options

- **Username and password** (a ticket that expires every two hours): more code for renewal, and the password would grant everything the user can do.
- **Trusting the cluster CA** instead of pinning: survives certificate renewals, but the node's certificate must then name the address Oblak uses, which it often doesn't when connecting by IP. Pinning is simpler and stricter; the cost is updating the fingerprint when Proxmox renews its certificate, and the error message says so.
- **A Go Proxmox SDK**: it would cover far more of the API than Oblak uses, and the error mapping below is needed anyway.
- **Agent tokens in plain text** with the database file protected: a backup or a copy of the database would hand out access to every Docker host.

## Consequences

- **Errors are matched by wording.** Proxmox has no error codes, so the client maps its messages to the sentinels: `does not exist` → `ErrNotFound`, `already exists` → `ErrConflict`, `is locked` → `ErrLocked`, `is running` → `ErrRunning`, and for guest agent calls `not running` / `got timeout` → `ErrAgentNotRunning`, `No such file or directory` → `ErrFileNotFound`. `pve_test.go` pins each message, so a reworded one in a new Proxmox version shows up as a failing test. Every error keeps Proxmox's own message.
- **Quick changes finish without a task**: `POST …/config` and `PUT …/resize` may return no UPID. The client returns an empty TaskID and `WaitTask` treats it as done.
- **Setting net0 replaces the whole NIC**, so `Configure` reads the current net0 and changes only the bridge and VLAN tag, keeping the model, MAC address and firewall flag.
- **The host's IP comes from the guest agent**, skipping Docker's own interfaces (`docker0`, `br-…`, `veth…`), whose `172.17.0.1` would otherwise win, and waiting for DHCP, which can finish after the guest agent answers.
- **The IP is read once, when the host is provisioned.** Starting a stopped host doesn't read it again, so the tenant network's DHCP should give a VM the same address every time (it normally does for the same MAC; a reservation makes sure).
- **The test fixtures follow the API documentation** until they're replaced with responses captured from our Proxmox (`backend/internal/proxmox/pve/testdata/README.md`).
- **Losing the key file** means Oblak can no longer talk to existing Docker hosts: back it up with the database, but don't store the two in the same place outside the server.
