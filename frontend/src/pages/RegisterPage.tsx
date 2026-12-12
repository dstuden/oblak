import { Anchor } from '@mantine/core';
import { Link, Navigate, useNavigate } from 'react-router';
import { useMe, useRegister } from '../api/auth';
import { ApiError } from '../api/client';
import { AuthForm } from '../components/AuthForm';

export function RegisterPage() {
  const me = useMe();
  const register = useRegister();
  const navigate = useNavigate();

  if (me.data) return <Navigate to="/projects" replace />;

  return (
    <AuthForm
      title="Ustvarite nov račun"
      submitLabel="Registracija"
      passwordHint="Vsaj 8 znakov"
      loading={register.isPending}
      error={register.error ? registerErrorMessage(register.error) : null}
      onSubmit={(c) => register.mutate(c, { onSuccess: () => navigate('/projects', { replace: true }) })}
      footer={
        <>
          Že imate račun?{' '}
          <Anchor component={Link} to="/login">
            Prijava
          </Anchor>
        </>
      }
    />
  );
}

function registerErrorMessage(err: Error) {
  if (err instanceof ApiError) {
    if (err.status === 409) return 'Ta e-naslov je že registriran.';
    if (err.status === 400) {
      if (err.message.includes('password')) return 'Geslo mora imeti vsaj 8 znakov.';
      if (err.message.includes('email')) return 'Neveljaven e-naslov.';
    }
  }
  return 'Registracija ni uspela. Poskusite znova.';
}
