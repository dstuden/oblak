import { Alert, Anchor, Breadcrumbs, Button, Card, Group, List, Loader, Modal, Stack, Table, Text, Title } from '@mantine/core';
import { useDisclosure } from '@mantine/hooks';
import { Link, useNavigate, useParams } from 'react-router';
import { isApiError } from '../api/client';
import { usePlans } from '../api/deployments';
import { useHosts } from '../api/hosts';
import { useDeleteProject, useProject, type ProjectDetail } from '../api/projects';
import { StatusBadge } from '../components/StatusBadge';
import { deploymentUrl, formatDate, sourceLabel } from '../format';

export function ProjectDetailPage() {
  const id = Number(useParams().id);
  const project = useProject(id);

  if (project.isPending) return <Loader />;
  if (project.isError) {
    const notFound = isApiError(project.error, 404);
    return (
      <Alert color="red" title={notFound ? 'Projekt ne obstaja' : 'Napaka'}>
        {notFound ? 'Ta projekt ne obstaja ali do njega nimate dostopa.' : 'Projekta ni bilo mogoče naložiti.'}{' '}
        <Anchor component={Link} to="/projects" inherit>
          Nazaj na projekte
        </Anchor>
      </Alert>
    );
  }
  return <ProjectView p={project.data} />;
}

function ProjectView({ p }: { p: ProjectDetail }) {
  const plans = usePlans().data ?? [];
  const hosts = useHosts().data ?? [];
  const remove = useDeleteProject();
  const navigate = useNavigate();
  const [confirming, { open, close }] = useDisclosure(false);

  return (
    <Stack>
      <Breadcrumbs>
        <Anchor component={Link} to="/projects">
          Projekti
        </Anchor>
        <Text>{p.name}</Text>
      </Breadcrumbs>

      <Group justify="space-between">
        <div>
          <Title order={2}>{p.name}</Title>
          <Text size="sm" c="dimmed">
            Ustvarjen {formatDate(p.createdAt)}
          </Text>
        </div>
        <Group gap="xs">
          <Button component={Link} to={`/projects/${p.id}/deployments/new`}>
            Nova namestitev
          </Button>
          <Button color="red" variant="light" onClick={open}>
            Izbriši projekt
          </Button>
        </Group>
      </Group>

      {p.deployments.length === 0 ? (
        <Card withBorder p="xl">
          <Stack align="center" gap="xs">
            <Text fw={500}>V tem projektu še ni namestitev</Text>
            <Text c="dimmed" size="sm">
              Zaženite Docker sliko, npr. <code>nginx:latest</code>, in jo odprite v brskalniku.
            </Text>
            <Button mt="sm" component={Link} to={`/projects/${p.id}/deployments/new`}>
              Ustvari prvo namestitev
            </Button>
          </Stack>
        </Card>
      ) : (
        <Card withBorder p={0}>
          <Table highlightOnHover verticalSpacing="sm">
            <Table.Thead>
              <Table.Tr>
                <Table.Th>Ime</Table.Th>
                <Table.Th>Stanje</Table.Th>
                <Table.Th>Vir</Table.Th>
                <Table.Th>Strežnik</Table.Th>
                <Table.Th>Naslov</Table.Th>
              </Table.Tr>
            </Table.Thead>
            <Table.Tbody>
              {p.deployments.map((d) => {
                const host = hosts.find((h) => h.id === d.hostId);
                const url = deploymentUrl(d, host?.ip);
                return (
                  <Table.Tr key={d.id} style={{ cursor: 'pointer' }} onClick={() => navigate(`/deployments/${d.id}`)}>
                    <Table.Td fw={500}>{d.name}</Table.Td>
                    <Table.Td>
                      <StatusBadge status={d.status} />
                    </Table.Td>
                    <Table.Td ff="monospace" fz="sm">
                      {sourceLabel(d)}
                    </Table.Td>
                    <Table.Td>
                      {d.hostId !== null ? (
                        <Anchor component={Link} to={`/hosts/${d.hostId}`} inherit onClick={(e) => e.stopPropagation()}>
                          {host?.name ?? '…'}
                        </Anchor>
                      ) : (
                        <Text span c="dimmed" inherit>
                          lokalno · {plans.find((pl) => pl.id === d.planId)?.name ?? d.planId}
                        </Text>
                      )}
                    </Table.Td>
                    <Table.Td>
                      {url && d.status === 'running' ? (
                        <Anchor href={url} target="_blank" rel="noreferrer" inherit onClick={(e) => e.stopPropagation()}>
                          {url.replace(/^https?:\/\//, '')}
                        </Anchor>
                      ) : (
                        <Text c="dimmed">—</Text>
                      )}
                    </Table.Td>
                  </Table.Tr>
                );
              })}
            </Table.Tbody>
          </Table>
        </Card>
      )}

      <Modal opened={confirming} onClose={close} title="Izbriši projekt">
        <Stack>
          <Text>
            Ali res želite izbrisati projekt <b>{p.name}</b>? Tega dejanja ni mogoče razveljaviti.
          </Text>
          {p.deployments.length > 0 && (
            <div>
              <Text size="sm">Ustavljene in odstranjene bodo tudi te namestitve:</Text>
              <List size="sm" mt={4}>
                {p.deployments.map((d) => (
                  <List.Item key={d.id}>{d.name}</List.Item>
                ))}
              </List>
            </div>
          )}
          {remove.error && (
            <Alert color="red">
              {isApiError(remove.error, 409)
                ? 'Ena od namestitev se še pripravlja. Poskusite čez trenutek.'
                : 'Brisanje ni uspelo.'}
            </Alert>
          )}
          <Group justify="flex-end">
            <Button variant="default" onClick={close}>
              Prekliči
            </Button>
            <Button
              color="red"
              loading={remove.isPending}
              onClick={() => remove.mutate(p.id, { onSuccess: () => navigate('/projects', { replace: true }) })}
            >
              Izbriši
            </Button>
          </Group>
        </Stack>
      </Modal>
    </Stack>
  );
}
