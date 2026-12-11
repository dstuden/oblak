import { AppShell, Badge, Button, Group, Text, Title } from '@mantine/core';
import { Outlet, useNavigate } from 'react-router';
import { useLogout, useMe } from '../api/auth';

export function Layout() {
  const { data: user } = useMe();
  const logout = useLogout();
  const navigate = useNavigate();

  return (
    <AppShell header={{ height: 56 }} padding="md">
      <AppShell.Header>
        <Group h="100%" px="md" justify="space-between">
          <Title order={3}>☁️ Oblak</Title>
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
