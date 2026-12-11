import { Anchor, AppShell, Badge, Button, Group, Text, Title } from '@mantine/core';
import { Link, Outlet, useNavigate } from 'react-router';
import { useLogout, useMe } from '../api/auth';
import { useHealth } from '../api/health';

export function Layout() {
  const { data: user } = useMe();
  const health = useHealth();
  const logout = useLogout();
  const navigate = useNavigate();

  return (
    <AppShell header={{ height: 56 }} padding="md">
      <AppShell.Header>
        <Group h="100%" px="md" justify="space-between">
          <Group gap="sm">
            <Anchor component={Link} to="/" underline="never" c="inherit">
              <Title order={3}>☁️ Oblak</Title>
            </Anchor>
            {health.data?.runtime === 'fake' && (
              <Badge color="yellow" variant="light" title="Namestitve se ne zaganjajo zares (OBLAK_RUNTIME=fake)">
                testni način
              </Badge>
            )}
          </Group>
          {user && (
            <Group gap="sm">
              {user.isAdmin && <Badge color="grape">skrbnik</Badge>}
              <Text size="sm">{user.email}</Text>
              <Button
                variant="default"
                size="xs"
                loading={logout.isPending}
                onClick={() => logout.mutate(undefined, { onSuccess: () => navigate('/login') })}
              >
                Odjava
              </Button>
            </Group>
          )}
        </Group>
      </AppShell.Header>
      <AppShell.Main>
        <Outlet />
      </AppShell.Main>
    </AppShell>
  );
}
