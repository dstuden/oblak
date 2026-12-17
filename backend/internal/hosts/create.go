package hosts

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"oblak/internal/auth"
	"oblak/internal/plans"
	"oblak/internal/proxmox"
)

// CreateInput is what a User submits to create a Docker host.
type CreateInput struct {
	Name   string
	PlanID string
}

const MaxNameLength = 64

// Create validates the input, stores the Docker host as provisioning and
// creates its VM in the background. Poll Get for the result.
func (s *Service) Create(ctx context.Context, actor auth.User, in CreateInput) (Host, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return Host{}, &ValidationError{"name is required"}
	}
	if utf8.RuneCountInString(name) > MaxNameLength {
		return Host{}, &ValidationError{fmt.Sprintf("name must be at most %d characters", MaxNameLength)}
	}
	if _, ok := plans.HostPlanByID(in.PlanID); !ok {
		return Host{}, &ValidationError{"unknown plan"}
	}

	h, err := s.store.CreateHost(ctx, Host{
		UserID:    actor.ID,
		Name:      name,
		PlanID:    in.PlanID,
		Status:    StatusProvisioning,
		CreatedAt: s.now(),
	})
	if err != nil {
		return Host{}, err
	}

	// A brand-new id: nobody else can hold this lock yet.
	s.lock(h.ID).Lock()
	s.background(h.ID, provisionTimeout, func(ctx context.Context) { s.provision(ctx, h) })
	return h, nil
}

// provision runs in the background with the Docker host's lock held. If it
// fails, it deletes whatever VM it made, so a failed Docker host costs nothing.
func (s *Service) provision(ctx context.Context, h Host) {
	ip, token, err := s.buildVM(ctx, &h)
	if errors.Is(err, context.Canceled) {
		return // Oblak is shutting down; RecoverInterrupted handles it on the next start.
	}
	if err != nil {
		msg := "provisioning failed: " + err.Error()
		if h.VMID != 0 {
			// The job's own deadline may be what failed, so clean up with a fresh one.
			cleanup, cancel := context.WithTimeout(s.jobsCtx, deleteTimeout)
			defer cancel()
			if cerr := s.destroyVM(cleanup, h.VMID); cerr != nil {
				msg += "; removing the VM also failed, delete the Docker host to retry: " + cerr.Error()
			} else {
				s.setVM(ctx, h.ID, 0)
			}
		}
		s.setStatus(ctx, h.ID, StatusFailed, msg)
		return
	}
	if err := s.store.SetHostReady(context.WithoutCancel(ctx), h.ID, ip, token); err != nil {
		s.setStatus(ctx, h.ID, StatusFailed, "provisioning failed: save result: "+err.Error())
	}
}

// buildVM creates, sizes and starts the VM, then hands the Docker agent its
// token. It sets h.VMID as soon as a VM id is taken, so the caller can clean up.
func (s *Service) buildVM(ctx context.Context, h *Host) (ip, token string, err error) {
	plan, ok := plans.HostPlanByID(h.PlanID)
	if !ok {
		return "", "", fmt.Errorf("unknown plan %q", h.PlanID)
	}

	cloneTask, err := s.cloneTemplate(ctx, h)
	if err != nil {
		return "", "", fmt.Errorf("clone template: %w", err)
	}
	if err := s.wait(ctx, cloneTask); err != nil {
		return "", "", fmt.Errorf("clone template: %w", err)
	}

	cfg := proxmox.Config{
		Cores:    plan.Cores,
		MemoryMB: plan.MemoryMB,
		CIUser:   s.cfg.CIUser,
		IPConfig: "ip=dhcp",
		Bridge:   s.cfg.Bridge,
		VLANTag:  s.cfg.VLANTag,
	}
	if err := s.run(ctx, func() (proxmox.TaskID, error) { return s.px.Configure(ctx, h.VMID, cfg) }); err != nil {
		return "", "", fmt.Errorf("configure: %w", err)
	}

	st, err := s.px.Status(ctx, h.VMID)
	if err != nil {
		return "", "", fmt.Errorf("read disk size: %w", err)
	}
	if grow := plan.DiskGB - st.DiskGB; grow > 0 {
		if err := s.run(ctx, func() (proxmox.TaskID, error) { return s.px.GrowDisk(ctx, h.VMID, "scsi0", grow) }); err != nil {
			return "", "", fmt.Errorf("grow disk: %w", err)
		}
	}

	if err := s.run(ctx, func() (proxmox.TaskID, error) { return s.px.Power(ctx, h.VMID, proxmox.Start) }); err != nil {
		return "", "", fmt.Errorf("start: %w", err)
	}

	bootCtx, cancel := context.WithTimeout(ctx, s.BootTimeout)
	defer cancel()
	if err := proxmox.WaitAgent(bootCtx, s.px, h.VMID, s.PollInterval); err != nil {
		if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			return "", "", fmt.Errorf("the VM's guest agent didn't answer within %s", s.BootTimeout)
		}
		return "", "", fmt.Errorf("wait for boot: %w", err)
	}

	ip, err = s.vmAddress(ctx, h.VMID)
	if err != nil {
		return "", "", err
	}

	token, err = newToken()
	if err != nil {
		return "", "", err
	}
	if err := s.px.AgentWriteFile(ctx, h.VMID, agentTokenPath, []byte(token)); err != nil {
		return "", "", fmt.Errorf("write agent token: %w", err)
	}
	return ip, token, nil
}

// cloneTemplate takes a free VM id, records it, and starts the clone. Oblak's
// own jobs take ids one at a time; a VM created outside Oblak in the meantime
// shows up as ErrConflict, and then the next free id is tried.
func (s *Service) cloneTemplate(ctx context.Context, h *Host) (proxmox.TaskID, error) {
	s.allocMu.Lock()
	defer s.allocMu.Unlock()

	const attempts = 3
	var lastErr error
	for range attempts {
		vmid, err := s.px.NextID(ctx)
		if err != nil {
			return "", err
		}
		if err := s.store.SetHostVM(ctx, h.ID, vmid); err != nil {
			return "", err
		}
		h.VMID = vmid
		task, err := s.px.Clone(ctx, proxmox.CloneRequest{
			Template: s.cfg.Template,
			NewID:    vmid,
			Name:     vmName(h.ID, h.Name),
			Pool:     s.cfg.Pool,
		})
		if errors.Is(err, proxmox.ErrConflict) {
			lastErr = err
			continue
		}
		return task, err
	}
	return "", lastErr
}

// vmAddress returns the VM's first non-loopback IPv4 address.
func (s *Service) vmAddress(ctx context.Context, vmid proxmox.VMID) (string, error) {
	ifaces, err := s.px.AgentInterfaces(ctx, vmid)
	if err != nil {
		return "", fmt.Errorf("read network interfaces: %w", err)
	}
	for _, iface := range ifaces {
		for _, p := range iface.Addresses {
			if a := p.Addr(); a.Is4() && !a.IsLoopback() {
				return a.String(), nil
			}
		}
	}
	return "", errors.New("the VM has no IPv4 address")
}

// destroyVM stops and deletes a VM. A VM that's already gone is not an error.
func (s *Service) destroyVM(ctx context.Context, vmid proxmox.VMID) error {
	for {
		st, err := s.px.Status(ctx, vmid)
		if errors.Is(err, proxmox.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if st.Lock != "" {
			// A task still holds it, e.g. a clone that outlived its job.
			if err := sleep(ctx, s.PollInterval); err != nil {
				return err
			}
			continue
		}
		if st.State == proxmox.Running {
			if err := s.run(ctx, func() (proxmox.TaskID, error) { return s.px.Power(ctx, vmid, proxmox.Stop) }); err != nil {
				return fmt.Errorf("stop: %w", err)
			}
		}
		err = s.run(ctx, func() (proxmox.TaskID, error) { return s.px.Delete(ctx, vmid) })
		if errors.Is(err, proxmox.ErrNotFound) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("delete: %w", err)
		}
		return nil
	}
}

// run starts a Proxmox task and waits for it to end.
func (s *Service) run(ctx context.Context, start func() (proxmox.TaskID, error)) error {
	task, err := start()
	if err != nil {
		return err
	}
	return s.wait(ctx, task)
}

func (s *Service) wait(ctx context.Context, task proxmox.TaskID) error {
	return proxmox.WaitTask(ctx, s.px, task, s.PollInterval)
}

// vmName is the VM's name in Proxmox: oblak-h<id>-<the Docker host's name>,
// lowercased, with anything but letters and digits turned into dashes, so it's
// a valid DNS name. The id keeps it unique; the name helps when reading the
// Proxmox UI.
func vmName(id int64, name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	slug := strings.TrimRight(b.String(), "-")
	if len(slug) > 40 {
		slug = strings.TrimRight(slug[:40], "-")
	}
	if slug == "" {
		return fmt.Sprintf("oblak-h%d", id)
	}
	return fmt.Sprintf("oblak-h%d-%s", id, slug)
}

func newToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
