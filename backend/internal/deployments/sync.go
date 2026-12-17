package deployments

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"oblak/internal/runtime"
)

// RecoverInterrupted marks Deployments that were mid-deploy when Oblak last
// stopped as failed; their background jobs died with the process. Call it once
// at startup, before serving requests.
func (s *Service) RecoverInterrupted(ctx context.Context) error {
	list, err := s.store.AllDeployments(ctx)
	if err != nil {
		return err
	}
	for _, d := range list {
		if d.Status == StatusPending {
			s.setStatus(ctx, d.ID, StatusFailed, "deploy was interrupted by a restart of Oblak; start it again")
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

// SyncStatuses brings stored Status in line with what the Runtime observes, so
// a container that crashed or was stopped outside Oblak shows up correctly.
// Pending and failed Deployments are left alone, and so is any Deployment
// whose lock is held (an action or deploy is in progress).
func (s *Service) SyncStatuses(ctx context.Context) {
	list, err := s.store.AllDeployments(ctx)
	if err != nil {
		slog.Error("status sync: list deployments", "err", err)
		return
	}
	for _, d := range list {
		if d.Status != StatusRunning && d.Status != StatusStopped {
			continue
		}
		lock := s.lock(d.ID)
		if !lock.TryLock() {
			continue
		}
		s.syncOne(ctx, d.ID)
		lock.Unlock()
	}
}

func (s *Service) syncOne(ctx context.Context, id int64) {
	// Re-read under the lock: an action may have changed it since we listed.
	d, err := s.store.DeploymentByID(ctx, id)
	if err != nil {
		return
	}
	state, err := s.rt.State(ctx, id)
	if errors.Is(err, runtime.ErrUnavailable) {
		// Its Docker host stopped or failed: the containers stopped with it,
		// and they have no restart policy, so they won't come back by themselves.
		if d.Status == StatusRunning {
			slog.Info("status sync: docker host not running", "id", id)
			s.setStatus(ctx, id, StatusFailed, "its docker host is not running; start the docker host, then start this deployment")
		}
		return
	}
	if err != nil {
		slog.Warn("status sync: runtime state", "id", id, "err", err)
		return
	}
	next, msg := reconcile(d.Status, state)
	if next != d.Status {
		slog.Info("status sync", "id", id, "from", d.Status, "to", next)
		s.setStatus(ctx, id, next, msg)
	}
}

// reconcile decides the new Status from the stored one and the observed State.
// The Runtime can't tell a crash from a deliberate stop, but we can: we know
// whether the User asked for it to be stopped.
func reconcile(stored Status, observed runtime.State) (Status, string) {
	switch {
	case observed == runtime.StateMissing:
		return StatusFailed, "the deployment no longer exists in the runtime"
	case stored == StatusRunning && observed == runtime.StateNotRunning:
		return StatusFailed, "the deployment stopped unexpectedly; check the logs"
	case stored == StatusStopped && observed == runtime.StateRunning:
		return StatusRunning, "" // started outside Oblak
	default:
		return stored, ""
	}
}
