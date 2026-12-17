package hosts

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"oblak/internal/proxmox"
)

// RecoverInterrupted deals with jobs that died with the last Oblak process.
// A Docker host that was provisioning becomes failed; its VM id stays in the
// database, so starting it again (or deleting it) removes the half-built VM.
// A Docker host that was deleting resumes deleting. Call it once at startup,
// before serving requests.
func (s *Service) RecoverInterrupted(ctx context.Context) error {
	list, err := s.store.AllHosts(ctx)
	if err != nil {
		return err
	}
	for _, h := range list {
		switch h.Status {
		case StatusProvisioning:
			s.setStatus(ctx, h.ID, StatusFailed, "provisioning was interrupted by a restart of Oblak; start it again to retry")
		case StatusDeleting:
			s.lock(h.ID).Lock()
			s.background(h.ID, deleteTimeout, func(ctx context.Context) { s.deleteHost(ctx, h) })
		}
	}
	return nil
}

// RunStatusSync calls SyncStatuses every interval until ctx is cancelled.
func (s *Service) RunStatusSync(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.SyncStatuses(ctx)
		}
	}
}

// SyncStatuses brings stored Status in line with what Proxmox reports, so a VM
// that was shut down from inside, or deleted in the Proxmox UI, shows up
// correctly. Only running and stopped Docker hosts are checked, and any whose
// lock is held (a job or action is in progress) is skipped.
func (s *Service) SyncStatuses(ctx context.Context) {
	list, err := s.store.AllHosts(ctx)
	if err != nil {
		slog.Error("host status sync: list docker hosts", "err", err)
		return
	}
	for _, h := range list {
		if (h.Status != StatusRunning && h.Status != StatusStopped) || h.VMID == 0 {
			continue
		}
		lock := s.lock(h.ID)
		if !lock.TryLock() {
			continue
		}
		s.syncOne(ctx, h.ID)
		lock.Unlock()
	}
}

func (s *Service) syncOne(ctx context.Context, id int64) {
	// Re-read under the lock: an action may have changed it since we listed.
	h, err := s.store.HostByID(ctx, id)
	if err != nil {
		return
	}
	st, err := s.px.Status(ctx, h.VMID)
	missing := errors.Is(err, proxmox.ErrNotFound)
	if err != nil && !missing {
		slog.Warn("host status sync: proxmox status", "id", id, "vmid", h.VMID, "err", err)
		return
	}
	if !missing && st.Lock != "" {
		return // a Proxmox task is changing it; look again next time
	}
	next, msg := reconcile(h.Status, st.State, missing)
	if next != h.Status {
		slog.Info("host status sync", "id", id, "from", h.Status, "to", next)
		s.setStatus(ctx, id, next, msg)
	}
}

// reconcile decides the new Status from the stored one and what Proxmox
// reports. Unlike a container, a VM that powered off usually did so on
// purpose (someone ran `poweroff` inside it), so it becomes stopped, not
// failed, and can simply be started again.
func reconcile(stored Status, observed proxmox.PowerState, missing bool) (Status, string) {
	switch {
	case missing:
		return StatusFailed, "the VM no longer exists on Proxmox"
	case stored == StatusRunning && observed == proxmox.Stopped:
		return StatusStopped, ""
	case stored == StatusStopped && observed == proxmox.Running:
		return StatusRunning, "" // started outside Oblak
	default:
		return stored, ""
	}
}
