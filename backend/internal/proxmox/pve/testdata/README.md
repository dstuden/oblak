# Proxmox response fixtures

Responses the tests replay, one per endpoint Oblak reads. They follow the
shapes in the Proxmox VE API documentation; replace each one with a capture
from the real Proxmox (`pvesh get … --output-format json`, wrapped in
`{"data": …}`) so the tests check against what your version really sends.
Nothing in them is secret.

| File | Endpoint |
|---|---|
| `version.json` | `GET /version` |
| `status_current.json` | `GET /nodes/{node}/qemu/{vmid}/status/current` |
| `cluster_resources.json` | `GET /cluster/resources?type=vm` |
| `config.json` | `GET /nodes/{node}/qemu/{vmid}/config` |
| `task_running.json`, `task_ok.json`, `task_failed.json` | `GET /nodes/{node}/tasks/{upid}/status` |
| `network_get_interfaces.json` | `GET /nodes/{node}/qemu/{vmid}/agent/network-get-interfaces` |
| `rrddata.json` | `GET /nodes/{node}/qemu/{vmid}/rrddata?timeframe=hour&cf=AVERAGE` |
