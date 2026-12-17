package store

import (
	"context"

	"oblak/internal/secret"
)

func (s *Store) seal(v string) (string, error) {
	if s.secrets == nil {
		return v, nil
	}
	return s.secrets.Seal(v)
}

func (s *Store) open(v string) (string, error) {
	if !secret.IsSealed(v) {
		return v, nil
	}
	if s.secrets == nil {
		return "", secret.ErrWrongKey
	}
	return s.secrets.Open(v)
}

// sealPlaintextSecrets encrypts agent tokens stored before encryption
// existed. It runs on every Open; once they're all encrypted it changes
// nothing.
func (s *Store) sealPlaintextSecrets(ctx context.Context) error {
	if s.secrets == nil {
		return nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, agent_token FROM hosts WHERE agent_token != '' AND agent_token NOT LIKE 'enc:%'`)
	if err != nil {
		return err
	}
	type plain struct {
		id    int64
		token string
	}
	var todo []plain
	for rows.Next() {
		var p plain
		if err := rows.Scan(&p.id, &p.token); err != nil {
			rows.Close()
			return err
		}
		todo = append(todo, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	for _, p := range todo {
		sealed, err := s.secrets.Seal(p.token)
		if err != nil {
			return err
		}
		if _, err := s.db.ExecContext(ctx, `UPDATE hosts SET agent_token = ? WHERE id = ?`, sealed, p.id); err != nil {
			return err
		}
	}
	return nil
}
