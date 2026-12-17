package hosts

import (
	"context"
	"errors"
	"fmt"

	"oblak/internal/auth"
	"oblak/internal/proxmox"
)

// Start starts a stopped Docker host. A failed one is provisioned again from
// scratch in the background, after removing any VM it left behind. Running: no-op.
func (s *Service) Start(ctx context.Context, actor auth.User, id int64) (Host, error) {
	return s.act(ctx, actor, id, func(ctx context.Context, h Host) (Host, bool, error) {
		switch h.Status {
		case StatusStopped:
			return s.power(ctx, h, proxmox.Start, StatusRunning)
		case StatusFailed:
			return s.reprovision(h), false, nil
		default:
			return h, true, nil
		}
	})
}

// Stop shuts a running Docker host down gracefully. Anything else: no-op.
func (s *Service) Stop(ctx context.Context, actor auth.User, id int64) (Host, error) {
	return s.act(ctx, actor, id, func(ctx context.Context, h Host) (Host, bool, error) {
		if h.Status != StatusRunning {
			return h, true, nil
		}
		return s.power(ctx, h, proxmox.Shutdown, StatusStopped)
	})
}

// Reboot restarts a running Docker host. Otherwise it behaves like Start.
func (s *Service) Reboot(ctx context.Context, actor auth.User, id int64) (Host, error) {
	return s.act(ctx, actor, id, func(ctx context.Context, h Host) (Host, bool, error) {
		switch h.Status {
		case StatusRunning:
			return s.power(ctx, h, proxmox.Reboot, StatusRunning)
		case StatusStopped:
			return s.power(ctx, h, proxmox.Start, StatusRunning)
		case StatusFailed:
			return s.reprovision(h), false, nil
		default:
			return h, true, nil
		}
	})
}

// Delete marks the Docker host as deleting and removes its VM in the
// background; the Docker host disappears once that's done. If removing the VM
// fails, the Docker host becomes failed and Delete can be tried again.
//
// A Docker host that Deployments still run on is refused with
// ErrHasDeployments: removing them along with the VM would surprise the User.
func (s *Service) Delete(ctx context.Context, actor auth.User, id int64) (Host, error) {
	return s.act(ctx, actor, id, func(ctx context.Context, h Host) (Host, bool, error) {
		n, err := s.store.CountDeploymentsOnHost(ctx, h.ID)
		if err != nil {
			return h, true, err
		}
		if n > 0 {
			return h, true, ErrHasDeployments
		}
		return s.startDelete(h), false, nil
	})
}

// TeardownUser deletes every Docker host the User owns, VMs included, even
// ones with Deployments: the User's Projects and Deployments go too. Called
// before the User is deleted. Fails with ErrBusy, before changing anything, if
// a Docker host is busy (e.g. still provisioning).
//
// The VMs are removed in the background and the User's rows go away with the
// User, so a VM whose removal fails is left on Proxmox; the drift check that
// compares Proxmox with the database is the safety net for that.
func (s *Service) TeardownUser(ctx context.Context, userID int64) error {
	list, err := s.store.HostsByUser(ctx, userID)
	if err != nil {
		return err
	}
	for i, h := range list {
		if !s.lock(h.ID).TryLock() {
			for _, taken := range list[:i] {
				s.lock(taken.ID).Unlock()
			}
			return ErrBusy
		}
	}
	for _, h := range list {
		s.startDelete(h) // hands each lock to its delete job
	}
	return nil
}

// act loads the Docker host, takes its lock (or fails with ErrBusy) and runs
// fn. fn returns the Docker host to report, whether to release the lock now
// (false means fn handed it to a background job), and an error.
func (s *Service) act(ctx context.Context, actor auth.User, id int64,
	fn func(ctx context.Context, h Host) (Host, bool, error)) (Host, error) {
	if _, err := s.Get(ctx, actor, id); err != nil {
		return Host{}, err
	}
	lock := s.lock(id)
	if !lock.TryLock() {
		return Host{}, ErrBusy
	}
	// Re-read under the lock: a background job may have just changed it.
	h, err := s.store.HostByID(ctx, id)
	if err != nil {
		lock.Unlock()
		return Host{}, err
	}

	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), actionTimeout)
	defer cancel()
	h, release, err := fn(ctx, h)
	if release {
		lock.Unlock()
	}
	return h, err
}

// power runs a power action and waits for it. If Proxmox doesn't carry it
// out, the Docker host keeps its Status (the VM didn't change) and the error
// is reported to the User.
func (s *Service) power(ctx context.Context, h Host, action proxmox.PowerAction, onSuccess Status) (Host, bool, error) {
	if err := s.run(ctx, func() (proxmox.TaskID, error) { return s.px.Power(ctx, h.VMID, action) }); err != nil {
		return h, true, fmt.Errorf("%w: %s: %v", ErrActionFailed, action, err)
	}
	s.setStatus(ctx, h.ID, onSuccess, "")
	h.Status, h.Error = onSuccess, ""
	return h, true, nil
}

// reprovision removes whatever VM a failed Docker host left behind and
// provisions it again in the background. The caller's lock is handed over.
func (s *Service) reprovision(h Host) Host {
	s.setStatus(context.Background(), h.ID, StatusProvisioning, "")
	h.Status, h.Error = StatusProvisioning, ""
	job := h // the job changes its copy; h is returned to the caller right away
	s.background(h.ID, provisionTimeout, func(ctx context.Context) {
		if job.VMID != 0 {
			if err := s.destroyVM(ctx, job.VMID); err != nil {
				s.setStatus(ctx, job.ID, StatusFailed, "removing the old VM failed: "+err.Error())
				return
			}
			s.setVM(ctx, job.ID, 0)
			job.VMID = 0
		}
		s.provision(ctx, job)
	})
	return h
}

// startDelete marks the Docker host deleting and removes it in the
// background. The caller's lock is handed over.
func (s *Service) startDelete(h Host) Host {
	s.setStatus(context.Background(), h.ID, StatusDeleting, "")
	h.Status, h.Error = StatusDeleting, ""
	s.background(h.ID, deleteTimeout, func(ctx context.Context) { s.deleteHost(ctx, h) })
	return h
}

// deleteHost runs in the background with the Docker host's lock held.
func (s *Service) deleteHost(ctx context.Context, h Host) {
	if h.VMID != 0 {
		if err := s.destroyVM(ctx, h.VMID); err != nil {
			if errors.Is(ctx.Err(), context.Canceled) {
				return // shutting down; RecoverInterrupted resumes the delete.
			}
			s.setStatus(ctx, h.ID, StatusFailed, "deleting failed: "+err.Error())
			return
		}
	}
	if err := s.store.DeleteHost(context.WithoutCancel(ctx), h.ID); err != nil {
		s.setStatus(ctx, h.ID, StatusFailed, "deleting failed: "+err.Error())
		return
	}
	s.locks.Delete(h.ID)
}
