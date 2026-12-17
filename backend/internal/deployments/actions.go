package deployments

import (
	"context"
	"errors"

	"oblak/internal/auth"
	"oblak/internal/runtime"
)

// Start starts a stopped Deployment. A failed one is redeployed from scratch
// in the background (it may never have had a container). Running: no-op.
func (s *Service) Start(ctx context.Context, actor auth.User, id int64) (Deployment, error) {
	return s.act(ctx, actor, id, func(ctx context.Context, d Deployment) (Deployment, bool) {
		switch d.Status {
		case StatusRunning:
			return d, true
		case StatusFailed:
			return s.redeploy(d), false
		default:
			return s.runSync(ctx, d, StatusRunning, s.rt.Start), true
		}
	})
}

// Stop stops a running Deployment. Anything else: no-op.
func (s *Service) Stop(ctx context.Context, actor auth.User, id int64) (Deployment, error) {
	return s.act(ctx, actor, id, func(ctx context.Context, d Deployment) (Deployment, bool) {
		if d.Status != StatusRunning {
			return d, true
		}
		return s.runSync(ctx, d, StatusStopped, s.rt.Stop), true
	})
}

// Restart stops and starts a running Deployment. Otherwise it behaves like Start.
func (s *Service) Restart(ctx context.Context, actor auth.User, id int64) (Deployment, error) {
	return s.act(ctx, actor, id, func(ctx context.Context, d Deployment) (Deployment, bool) {
		switch d.Status {
		case StatusFailed:
			return s.redeploy(d), false
		case StatusRunning:
			if err := s.rt.Stop(ctx, d.ID); err != nil {
				return s.fail(ctx, d, err), true
			}
		}
		return s.runSync(ctx, d, StatusRunning, s.rt.Start), true
	})
}

// Delete removes the Deployment from the Runtime and the database.
func (s *Service) Delete(ctx context.Context, actor auth.User, id int64) error {
	var removeErr error
	_, err := s.act(ctx, actor, id, func(ctx context.Context, d Deployment) (Deployment, bool) {
		removeErr = s.remove(ctx, d.ID)
		return d, true
	})
	if err != nil {
		return err
	}
	return removeErr
}

// Logs returns the last tail lines of the Deployment's output.
func (s *Service) Logs(ctx context.Context, actor auth.User, id int64, tail int) (string, error) {
	d, err := s.Get(ctx, actor, id)
	if err != nil {
		return "", err
	}
	logs, err := s.rt.Logs(ctx, d.ID, tail)
	if errors.Is(err, runtime.ErrMissing) || errors.Is(err, runtime.ErrUnavailable) {
		return "", nil
	}
	return logs, err
}

// TeardownProject removes every Deployment of a Project from the Runtime and
// the database. Called by projects.Service before it deletes the Project.
// Fails with ErrBusy if any Deployment is mid-deploy.
func (s *Service) TeardownProject(ctx context.Context, projectID int64) error {
	list, err := s.store.DeploymentsByProject(ctx, projectID)
	if err != nil {
		return err
	}
	for _, d := range list {
		lock := s.lock(d.ID)
		if !lock.TryLock() {
			return ErrBusy
		}
		err := s.remove(ctx, d.ID)
		lock.Unlock()
		if err != nil {
			return err
		}
	}
	return nil
}

// act loads the Deployment, takes its lock (or fails with ErrBusy) and runs fn.
// fn returns the Deployment to report and whether to release the lock now;
// false means fn handed the lock to a background job.
func (s *Service) act(ctx context.Context, actor auth.User, id int64,
	fn func(ctx context.Context, d Deployment) (Deployment, bool)) (Deployment, error) {
	if _, err := s.Get(ctx, actor, id); err != nil {
		return Deployment{}, err
	}
	lock := s.lock(id)
	if !lock.TryLock() {
		return Deployment{}, ErrBusy
	}
	// Re-read under the lock: a background job may have just changed it.
	d, err := s.store.DeploymentByID(ctx, id)
	if err != nil {
		lock.Unlock()
		return Deployment{}, err
	}

	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), actionTimeout)
	defer cancel()
	d, release := fn(ctx, d)
	if release {
		lock.Unlock()
	}
	return d, nil
}

// runSync calls a quick Runtime action and records the outcome.
func (s *Service) runSync(ctx context.Context, d Deployment, onSuccess Status,
	action func(context.Context, int64) error) Deployment {
	if err := action(ctx, d.ID); err != nil {
		return s.fail(ctx, d, err)
	}
	s.setStatus(ctx, d.ID, onSuccess, "")
	d.Status, d.Error = onSuccess, ""
	return d
}

// redeploy throws away whatever the Runtime has and deploys again in the
// background. The caller's lock is handed over to the background job.
func (s *Service) redeploy(d Deployment) Deployment {
	s.setStatus(context.Background(), d.ID, StatusPending, "")
	d.Status, d.Error = StatusPending, ""
	s.background(d.ID, jobTimeout(d), func(ctx context.Context) {
		if err := s.rt.Remove(ctx, d.ID); err != nil {
			s.setStatus(ctx, d.ID, StatusFailed, err.Error())
			return
		}
		s.deploy(ctx, d)
	})
	return d
}

func (s *Service) fail(ctx context.Context, d Deployment, err error) Deployment {
	s.setStatus(ctx, d.ID, StatusFailed, err.Error())
	d.Status, d.Error = StatusFailed, err.Error()
	return d
}

func (s *Service) remove(ctx context.Context, id int64) error {
	if err := s.rt.Remove(ctx, id); err != nil {
		return err
	}
	if err := s.store.DeleteDeployment(ctx, id); err != nil {
		return err
	}
	s.locks.Delete(id)
	return nil
}
