import { Anchor, AppShell, Box, Button, Container, Divider, Group, SimpleGrid, Stack, Text } from '@mantine/core';
import type { ReactNode } from 'react';
import { Link, NavLink, Outlet } from 'react-router';
import { useMe } from '../api/auth';
import { Logo } from './Logo';

/** Header and footer for the public pages (landing, pricing, docs). */
export function PublicLayout() {
  const { data: user } = useMe();

  return (
    <AppShell header={{ height: 64 }}>
      <AppShell.Header>
        <Container size="lg" h="100%">
          <Group h="100%" justify="space-between">
            <Group gap="xl">
              <Logo to="/" />
              <Group gap="lg" visibleFrom="sm">
                <NavItem to="/pricing">Cenik</NavItem>
                <NavItem to="/docs">Dokumentacija</NavItem>
              </Group>
            </Group>
            {user ? (
              <Button component={Link} to="/projects">
                Nadzorna plošča
              </Button>
            ) : (
              <Group gap="xs">
                <Button component={Link} to="/login" variant="default">
                  Prijava
                </Button>
                <Button component={Link} to="/register">
                  Registracija
                </Button>
              </Group>
            )}
          </Group>
        </Container>
      </AppShell.Header>

      <AppShell.Main>
        <Outlet />
        <Footer />
      </AppShell.Main>
    </AppShell>
  );
}

function NavItem({ to, children }: { to: string; children: ReactNode }) {
  return (
    <NavLink to={to} style={{ textDecoration: 'none' }}>
      {({ isActive }) => (
        <Text fw={500} c={isActive ? 'blue' : 'dark'}>
          {children}
        </Text>
      )}
    </NavLink>
  );
}

function Footer() {
  return (
    <Box component="footer" bg="gray.0" mt={80} py="xl">
      <Container size="lg">
        <SimpleGrid cols={{ base: 1, sm: 3 }}>
          <Stack gap={4}>
            <Text fw={700}>☁️ Oblak</Text>
            <Text size="sm" c="dimmed">
              Preprosta slovenska oblačna platforma za zagon vaših aplikacij.
            </Text>
          </Stack>
          <FooterColumn title="Produkt" links={[['/pricing', 'Cenik'], ['/docs', 'Dokumentacija']]} />
          <FooterColumn title="Uporabniški račun" links={[['/login', 'Prijava'], ['/register', 'Registracija']]} />
        </SimpleGrid>
        <Divider my="lg" />
        <Text size="xs" c="dimmed">
          © {new Date().getFullYear()} Oblak · študentski demo projekt
        </Text>
      </Container>
    </Box>
  );
}

function FooterColumn({ title, links }: { title: string; links: [string, string][] }) {
  return (
    <Stack gap={4}>
      <Text fw={600} size="sm">
        {title}
      </Text>
      {links.map(([to, label]) => (
        <Anchor key={to} component={Link} to={to} size="sm" c="dimmed">
          {label}
        </Anchor>
      ))}
    </Stack>
  );
}
