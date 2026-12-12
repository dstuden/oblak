import { Anchor } from '@mantine/core';
import { Link, Navigate, useLocation, useNavigate } from 'react-router';
import { useLogin, useMe } from '../api/auth';
import { ApiError } from '../api/client';
import { AuthForm } from '../components/AuthForm';

export function LoginPage() {
  const me = useMe();
  const login = useLogin();
  const navigate = useNavigate();
  const from = (useLocation().state as { from?: string } | null)?.from ?? '/projects';

  if (me.data) return <Navigate to={from} replace />;

  return (
    <AuthForm
      title="Prijava v nadzorno ploščo"
      submitLabel="Prijava"
      loading={login.isPending}
      error={login.error ? loginErrorMessage(login.error) : null}
      onSubmit={(c) => login.mutate(c, { onSuccess: () => navigate(from, { replace: true }) })}
      footer={
        <>
          Še nimate računa?{' '}
          <Anchor component={Link} to="/register">
            Registracija
          </Anchor>
        </>
      }
    />
  );
}

function loginErrorMessage(err: Error) {
  if (err instanceof ApiError && err.status === 401) return 'Napačen e-naslov ali geslo.';
  return 'Prijava ni uspela. Poskusite znova.';
}
