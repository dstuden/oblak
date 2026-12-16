import { Alert, Button, Card, Group, Loader, Stack, Table, Text, Title } from '@mantine/core';
import { useDisclosure } from '@mantine/hooks';
import { useNavigate } from 'react-router';
import { useHealth } from '../api/health';
import { useHostPlans, useHosts } from '../api/hosts';
import { CreateHostModal } from '../components/CreateHostModal';
import { HostStatusBadge } from '../components/HostStatusBadge';
import { formatDate } from '../format';

export function HostsPage() {
  const hosts = useHosts();
  const plans = useHostPlans().data ?? [];
  const health = useHealth();
  const navigate = useNavigate();
  const [creating, { open, close }] = useDisclosure(false);

  return (
    <Stack>
      <Group justify="space-between">
        <Title order={2}>Docker strežniki</Title>
        <Button onClick={open}>Nov Docker strežnik</Button>
      </Group>

      {health.data?.proxmox === 'fake' && (
        <Alert color="yellow" variant="light" title="Testni način">
          Docker strežniki so simulirani (OBLAK_PROXMOX=fake): virtualni strežniki ne nastajajo zares in ob ponovnem
          zagonu Oblaka izginejo.
        </Alert>
      )}

      {hosts.isPending && <Loader />}
      {hosts.isError && <Alert color="red">Docker strežnikov ni bilo mogoče naložiti.</Alert>}

      {hosts.data?.length === 0 && (
        <Card withBorder p="xl">
          <Stack align="center" gap="xs">
            <Text fw={500}>Še nimate nobenega Docker strežnika</Text>
            <Text c="dimmed" size="sm" ta="center" maw={480}>
              Docker strežnik je vaš lasten virtualni strežnik, na katerem bodo tekle vaše namestitve. Nihče drug ga ne
              uporablja.
            </Text>
            <Button mt="sm" onClick={open}>
              Ustvari prvi Docker strežnik
            </Button>
          </Stack>
        </Card>
      )}

      {hosts.data && hosts.data.length > 0 && (
        <Card withBorder p={0}>
          <Table highlightOnHover verticalSpacing="sm">
            <Table.Thead>
              <Table.Tr>
                <Table.Th>Ime</Table.Th>
                <Table.Th>Stanje</Table.Th>
                <Table.Th>Paket</Table.Th>
                <Table.Th>IP naslov</Table.Th>
                <Table.Th>Ustvarjen</Table.Th>
              </Table.Tr>
            </Table.Thead>
            <Table.Tbody>
              {hosts.data.map((h) => (
                <Table.Tr key={h.id} style={{ cursor: 'pointer' }} onClick={() => navigate(`/hosts/${h.id}`)}>
                  <Table.Td fw={500}>{h.name}</Table.Td>
                  <Table.Td>
                    <HostStatusBadge status={h.status} />
                  </Table.Td>
                  <Table.Td>{plans.find((p) => p.id === h.planId)?.name ?? h.planId}</Table.Td>
                  <Table.Td ff="monospace" fz="sm">
                    {h.ip || <Text c="dimmed">—</Text>}
                  </Table.Td>
                  <Table.Td>{formatDate(h.createdAt)}</Table.Td>
                </Table.Tr>
              ))}
            </Table.Tbody>
          </Table>
        </Card>
      )}

      <CreateHostModal opened={creating} onClose={close} />
    </Stack>
  );
}
