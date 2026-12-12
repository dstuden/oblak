import { Alert, Anchor, Button, Center, Paper, PasswordInput, Stack, Text, TextInput, Title } from '@mantine/core';
import { useState, type FormEvent, type ReactNode } from 'react';
import { Link } from 'react-router';
import type { Credentials } from '../api/auth';

interface Props {
  title: string;
  submitLabel: string;
  onSubmit: (c: Credentials) => void;
  loading: boolean;
  error: string | null;
  footer: ReactNode;
  passwordHint?: string;
}

/** The shared card used by the login and registration pages. */
export function AuthForm({ title, submitLabel, onSubmit, loading, error, footer, passwordHint }: Props) {
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');

  function handleSubmit(e: FormEvent) {
    e.preventDefault();
    onSubmit({ email, password });
  }

  return (
    <Center mih="100vh" bg="gray.0">
      <Paper withBorder shadow="sm" p="xl" w={380} radius="md">
        <form onSubmit={handleSubmit}>
          <Stack>
            <Anchor component={Link} to="/" underline="never" c="inherit" ta="center">
              <Title order={2}>☁️ Oblak</Title>
            </Anchor>
            <Text ta="center" c="dimmed">
              {title}
            </Text>
            {error && <Alert color="red">{error}</Alert>}
            <TextInput
              label="E-naslov"
              type="email"
              required
              autoComplete="email"
              value={email}
              onChange={(e) => setEmail(e.currentTarget.value)}
            />
            <PasswordInput
              label="Geslo"
              required
              description={passwordHint}
              value={password}
              onChange={(e) => setPassword(e.currentTarget.value)}
            />
            <Button type="submit" loading={loading} fullWidth>
              {submitLabel}
            </Button>
            <Text size="sm" ta="center">
              {footer}
            </Text>
          </Stack>
        </form>
      </Paper>
    </Center>
  );
}

