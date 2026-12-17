package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"oblak/internal/deployments"
	"oblak/internal/runtime"
)

var _ deployments.Store = (*Store)(nil)

const deploymentColumns = `id, project_id, name, source_type, image, container_port, env_json,
	compose_yaml, host_port, host_id, plan_id, status, error, created_at`

func (s *Store) CreateDeployment(ctx context.Context, d deployments.Deployment) (deployments.Deployment, error) {
	env, err := json.Marshal(d.Source.Env)
	if err != nil {
		return deployments.Deployment{}, err
	}
	if d.Source.Env == nil {
		env = []byte("{}")
	}
	var hostPort, hostID sql.NullInt64
	if d.HostPort != 0 {
		hostPort = sql.NullInt64{Int64: int64(d.HostPort), Valid: true}
	}
	if d.HostID != 0 {
		hostID = sql.NullInt64{Int64: d.HostID, Valid: true}
	}

	res, err := s.db.ExecContext(ctx, `
		INSERT INTO deployments (project_id, name, source_type, image, container_port, env_json,
			compose_yaml, host_port, host_id, plan_id, status, error, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		d.ProjectID, d.Name, d.Source.Type, d.Source.Image, d.Source.ContainerPort, string(env),
		d.Source.ComposeYAML, hostPort, hostID, d.PlanID, d.Status, d.Error, d.CreatedAt.Unix())
	if isUniqueViolation(err) && strings.Contains(err.Error(), "deployments.name") {
		return deployments.Deployment{}, deployments.ErrNameTaken
	}
	if err != nil {
		return deployments.Deployment{}, err
	}
	if d.ID, err = res.LastInsertId(); err != nil {
		return deployments.Deployment{}, err
	}
	d.CreatedAt = time.Unix(d.CreatedAt.Unix(), 0)
	return d, nil
}

func (s *Store) DeploymentByID(ctx context.Context, id int64) (deployments.Deployment, error) {
	d, err := scanDeployment(s.db.QueryRowContext(ctx,
		`SELECT `+deploymentColumns+` FROM deployments WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return deployments.Deployment{}, deployments.ErrNotFound
	}
	return d, err
}

func (s *Store) DeploymentsByProject(ctx context.Context, projectID int64) ([]deployments.Deployment, error) {
	return s.queryDeployments(ctx,
		`SELECT `+deploymentColumns+` FROM deployments WHERE project_id = ? ORDER BY id`, projectID)
}

func (s *Store) AllDeployments(ctx context.Context) ([]deployments.Deployment, error) {
	return s.queryDeployments(ctx, `SELECT `+deploymentColumns+` FROM deployments ORDER BY id`)
}

func (s *Store) DeploymentsByUser(ctx context.Context, userID int64) ([]deployments.Deployment, error) {
	return s.queryDeployments(ctx, `SELECT `+deploymentColumns+` FROM deployments
		WHERE project_id IN (SELECT id FROM projects WHERE user_id = ?) ORDER BY id`, userID)
}

func (s *Store) DeploymentsByHost(ctx context.Context, hostID int64) ([]deployments.Deployment, error) {
	return s.queryDeployments(ctx,
		`SELECT `+deploymentColumns+` FROM deployments WHERE host_id = ? ORDER BY id`, hostID)
}

func (s *Store) UpdateStatus(ctx context.Context, id int64, status deployments.Status, errMsg string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE deployments SET status = ?, error = ? WHERE id = ?`, status, errMsg, id)
	return err
}

func (s *Store) DeleteDeployment(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM deployments WHERE id = ?`, id)
	return err
}

func (s *Store) UsedHostPorts(ctx context.Context) ([]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT host_port FROM deployments WHERE host_port IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ports []int
	for rows.Next() {
		var p int
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		ports = append(ports, p)
	}
	return ports, rows.Err()
}

func (s *Store) queryDeployments(ctx context.Context, query string, args ...any) ([]deployments.Deployment, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []deployments.Deployment{}
	for rows.Next() {
		d, err := scanDeployment(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, d)
	}
	return list, rows.Err()
}

func scanDeployment(row scanner) (deployments.Deployment, error) {
	var (
		d          deployments.Deployment
		sourceType string
		envJSON    string
		hostPort   sql.NullInt64
		hostID     sql.NullInt64
		createdAt  int64
	)
	err := row.Scan(&d.ID, &d.ProjectID, &d.Name, &sourceType, &d.Source.Image, &d.Source.ContainerPort,
		&envJSON, &d.Source.ComposeYAML, &hostPort, &hostID, &d.PlanID, &d.Status, &d.Error, &createdAt)
	if err != nil {
		return deployments.Deployment{}, err
	}
	d.Source.Type = runtime.SourceType(sourceType)
	if err := json.Unmarshal([]byte(envJSON), &d.Source.Env); err != nil {
		return deployments.Deployment{}, err
	}
	d.HostPort = int(hostPort.Int64)
	d.HostID = hostID.Int64
	d.CreatedAt = time.Unix(createdAt, 0)
	return d, nil
}
