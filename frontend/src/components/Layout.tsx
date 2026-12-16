import { AppShell, Badge, Button, Group, Menu, Text } from '@mantine/core';
import { Link, Outlet, useNavigate } from 'react-router';
import { useLogout, useMe } from '../api/auth';
import { useHealth } from '../api/health';
import { Logo } from './Logo';

/** Header for the logged-in app (Projects, Deployments, Docker hosts, Profile). */
export function Layout() {
  const { data: user } = useMe();
  const health = useHealth();
  const logout = useLogout();
  const navigate = useNavigate();

  return (
    <AppShell header={{ height: 56 }} padding="md">
      <AppShell.Header>
        <Group h="100%" px="md" justify="space-between">
          <Group gap="lg">
            <Logo to="/projects" />
            <Button component={Link} to="/projects" variant="subtle" size="compact-md">
              Projekti
            </Button>
            <Button component={Link} to="/hosts" variant="subtle" size="compact-md">
              Docker strežniki
            </Button>
            {health.data?.runtime === 'fake' && (
              <Badge color="yellow" variant="light" title="Namestitve se ne zaganjajo zares (OBLAK_RUNTIME=fake)">
                testni način
              </Badge>
            )}
          </Group>
          {user && (
            <Group gap="sm">
              {user.isAdmin && <Badge color="grape">skrbnik</Badge>}
              <Menu position="bottom-end" width={200}>
                <Menu.Target>
                  <Button variant="default" size="xs" rightSection="▾">
                    <Text size="sm">{user.email}</Text>
                  </Button>
                </Menu.Target>
                <Menu.Dropdown>
                  <Menu.Item component={Link} to="/profile">
                    Profil
                  </Menu.Item>
                  <Menu.Item component={Link} to="/docs">
                    Dokumentacija
                  </Menu.Item>
                  <Menu.Item component={Link} to="/pricing">
                    Cenik
                  </Menu.Item>
                  <Menu.Divider />
                  <Menu.Item
                    color="red"
                    onClick={() => logout.mutate(undefined, { onSuccess: () => navigate('/login') })}
                  >
                    Odjava
                  </Menu.Item>
                </Menu.Dropdown>
              </Menu>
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
