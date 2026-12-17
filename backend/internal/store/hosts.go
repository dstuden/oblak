package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"oblak/internal/hosts"
	"oblak/internal/proxmox"
	"oblak/internal/runtime/routing"
)

var (
	_ hosts.Store    = (*Store)(nil)
	_ routing.Lookup = (*Store)(nil)
)

const hostColumns = `id, user_id, name, plan_id, status, error, vmid, ip, agent_token, agent_cert_sha256, created_at`

func (s *Store) CreateHost(ctx context.Context, h hosts.Host) (hosts.Host, error) {
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO hosts (user_id, name, plan_id, status, error, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		h.UserID, h.Name, h.PlanID, h.Status, h.Error, h.CreatedAt.Unix())
	if isUniqueViolation(err) && strings.Contains(err.Error(), "hosts.name") {
		return hosts.Host{}, hosts.ErrNameTaken
	}
	if err != nil {
		return hosts.Host{}, err
	}
	if h.ID, err = res.LastInsertId(); err != nil {
		return hosts.Host{}, err
	}
	h.CreatedAt = time.Unix(h.CreatedAt.Unix(), 0)
	return h, nil
}

func (s *Store) HostByID(ctx context.Context, id int64) (hosts.Host, error) {
	h, err := s.scanHost(s.db.QueryRowContext(ctx, `SELECT `+hostColumns+` FROM hosts WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return hosts.Host{}, hosts.ErrNotFound
	}
	return h, err
}

func (s *Store) HostsByUser(ctx context.Context, userID int64) ([]hosts.Host, error) {
	return s.queryHosts(ctx,
		`SELECT `+hostColumns+` FROM hosts WHERE user_id = ? ORDER BY created_at DESC, id DESC`, userID)
}

func (s *Store) AllHosts(ctx context.Context) ([]hosts.Host, error) {
	return s.queryHosts(ctx, `SELECT `+hostColumns+` FROM hosts ORDER BY id`)
}

func (s *Store) UpdateHostStatus(ctx context.Context, id int64, status hosts.Status, errMsg string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE hosts SET status = ?, error = ? WHERE id = ?`, status, errMsg, id)
	return err
}

func (s *Store) SetHostVM(ctx context.Context, id int64, vmid proxmox.VMID) error {
	var v sql.NullInt64
	if vmid != 0 {
		v = sql.NullInt64{Int64: int64(vmid), Valid: true}
	}
	_, err := s.db.ExecContext(ctx, `UPDATE hosts SET vmid = ? WHERE id = ?`, v, id)
	return err
}

func (s *Store) SetHostReady(ctx context.Context, id int64, ip, agentToken, agentCertSHA256 string) error {
	stored, err := s.seal(agentToken)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx,
		`UPDATE hosts SET status = ?, error = '', ip = ?, agent_token = ?, agent_cert_sha256 = ? WHERE id = ?`,
		hosts.StatusRunning, ip, stored, agentCertSHA256, id)
	return err
}

func (s *Store) DeleteHost(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM hosts WHERE id = ?`, id)
	return err
}

func (s *Store) CountDeploymentsOnHost(ctx context.Context, id int64) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM deployments WHERE host_id = ?`, id).Scan(&n)
	return n, err
}

// HostForDeployment returns the Docker host a Deployment runs on; ok is false
// for a local Deployment or one that doesn't exist.
func (s *Store) HostForDeployment(ctx context.Context, deploymentID int64) (hosts.Host, bool, error) {
	h, err := s.scanHost(s.db.QueryRowContext(ctx, `SELECT `+hostColumns+` FROM hosts
		WHERE id = (SELECT host_id FROM deployments WHERE id = ?)`, deploymentID))
	if errors.Is(err, sql.ErrNoRows) {
		return hosts.Host{}, false, nil
	}
	if err != nil {
		return hosts.Host{}, false, err
	}
	return h, true, nil
}

func (s *Store) queryHosts(ctx context.Context, query string, args ...any) ([]hosts.Host, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []hosts.Host{}
	for rows.Next() {
		h, err := s.scanHost(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, h)
	}
	return list, rows.Err()
}

func (s *Store) scanHost(row scanner) (hosts.Host, error) {
	var (
		h         hosts.Host
		vmid      sql.NullInt64
		createdAt int64
	)
	err := row.Scan(&h.ID, &h.UserID, &h.Name, &h.PlanID, &h.Status, &h.Error,
		&vmid, &h.IP, &h.AgentToken, &h.AgentCertSHA256, &createdAt)
	if err != nil {
		return hosts.Host{}, err
	}
	if h.AgentToken, err = s.open(h.AgentToken); err != nil {
		return hosts.Host{}, fmt.Errorf("docker host %d: %w", h.ID, err)
	}
	h.VMID = proxmox.VMID(vmid.Int64)
	h.CreatedAt = time.Unix(createdAt, 0)
	return h, nil
}
