import {
  Alert,
  Anchor,
  Breadcrumbs,
  Button,
  Card,
  Code,
  Group,
  Loader,
  Modal,
  SimpleGrid,
  Stack,
  Table,
  Text,
  Title,
} from '@mantine/core';
import { useDisclosure } from '@mantine/hooks';
import type { ReactNode } from 'react';
import { Link, useNavigate, useParams } from 'react-router';
import { isApiError } from '../api/client';
import {
  useDeleteDeployment,
  useDeployment,
  useDeploymentAction,
  usePlans,
  type Deployment,
} from '../api/deployments';
import { useHostOf } from '../api/hosts';
import { useProject } from '../api/projects';
import { HostStatusBadge } from '../components/HostStatusBadge';
import { LogViewer } from '../components/LogViewer';
import { StatusBadge } from '../components/StatusBadge';
import { deploymentUrl, formatDate, formatPlanSpecs, formatPrice } from '../format';

export function DeploymentDetailPage() {
  const id = Number(useParams().id);
  const deployment = useDeployment(id);

  if (deployment.isPending) return <Loader />;
  if (deployment.isError) {
    const notFound = isApiError(deployment.error, 404);
    return (
      <Alert color="red" title={notFound ? 'Namestitev ne obstaja' : 'Napaka'}>
        {notFound ? 'Ta namestitev ne obstaja ali do nje nimate dostopa.' : 'Namestitve ni bilo mogoče naložiti.'}{' '}
        <Anchor component={Link} to="/projects" inherit>
          Nazaj na projekte
        </Anchor>
      </Alert>
    );
  }
  return <DeploymentView d={deployment.data} />;
}

function DeploymentView({ d }: { d: Deployment }) {
  const project = useProject(d.projectId);
  const plan = usePlans().data?.find((p) => p.id === d.planId);
  const host = useHostOf(d.hostId).data;
  const action = useDeploymentAction(d);
  const remove = useDeleteDeployment(d);
  const navigate = useNavigate();
  const [confirming, { open, close }] = useDisclosure(false);

  const url = deploymentUrl(d, host?.ip);
  const busy = d.status === 'pending' || action.isPending;
  const env = d.source.type === 'image' ? Object.entries(d.source.env ?? {}) : [];

  return (
    <Stack>
      <Breadcrumbs>
        <Anchor component={Link} to="/projects">
          Projekti
        </Anchor>
        <Anchor component={Link} to={`/projects/${d.projectId}`}>
          {project.data?.name ?? '…'}
        </Anchor>
        <Text>{d.name}</Text>
      </Breadcrumbs>

      <Group justify="space-between">
        <Group gap="sm">
          <Title order={2}>{d.name}</Title>
          <StatusBadge status={d.status} />
        </Group>
        <Group gap="xs">
          {(d.status === 'stopped' || d.status === 'failed') && (
            <Button disabled={busy} loading={action.isPending && action.variables === 'start'} onClick={() => action.mutate('start')}>
              Zaženi
            </Button>
          )}
          {d.status === 'running' && (
            <>
              <Button
                variant="default"
                disabled={busy}
                loading={action.isPending && action.variables === 'restart'}
                onClick={() => action.mutate('restart')}
              >
                Ponovno zaženi
              </Button>
              <Button
                variant="default"
                disabled={busy}
                loading={action.isPending && action.variables === 'stop'}
                onClick={() => action.mutate('stop')}
              >
                Ustavi
              </Button>
            </>
          )}
          <Button color="red" variant="light" disabled={busy} onClick={open}>
            Izbriši
          </Button>
        </Group>
      </Group>

      {action.error && (
        <Alert color="red" withCloseButton onClose={() => action.reset()}>
          {busyOr(action.error, 'Dejanje ni uspelo.')}
        </Alert>
      )}
      {d.status === 'pending' &&
        (host?.status === 'provisioning' ? (
          <Alert color="blue">
            Čakamo, da se pripravi Docker strežnik <b>{host.name}</b>. Nato prenesemo sliko in zaženemo kontejner.
          </Alert>
        ) : (
          <Alert color="blue">Namestitev se pripravlja: prenašamo sliko in zaganjamo kontejner …</Alert>
        ))}
      {d.status === 'failed' && d.error && (
        <Alert color="red" title="Namestitev ni uspela">
          <Text size="sm" ff="monospace">
            {d.error}
          </Text>
          <Text size="sm" mt="xs">
            Kliknite »Zaženi« za ponovni poskus.
          </Text>
        </Alert>
      )}

      <Card withBorder>
        <SimpleGrid cols={{ base: 1, sm: 2, md: 4 }}>
          <Info label="Naslov">
            {url && d.status === 'running' ? (
              <Anchor href={url} target="_blank" rel="noreferrer">
                {url}
              </Anchor>
            ) : (
              <Text c="dimmed">{url ? `${url} (ne deluje)` : '—'}</Text>
            )}
          </Info>
          <Info label="Vir">
            {d.source.type === 'image' ? (
              <Code>{d.source.image}</Code>
            ) : (
              <Text>Compose datoteka</Text>
            )}
          </Info>
          {d.hostId !== null ? (
            <Info label="Docker strežnik">
              {host ? (
                <Group gap={6}>
                  <Anchor component={Link} to={`/hosts/${host.id}`}>
                    {host.name}
                  </Anchor>
                  {host.status !== 'running' && <HostStatusBadge status={host.status} />}
                </Group>
              ) : (
                <Text c="dimmed">…</Text>
              )}
            </Info>
          ) : (
            <Info label="Paket">
              {plan ? (
                <Text>
                  {plan.name} · {formatPrice(plan.priceEurCents)}/mesec
                  <Text span size="xs" c="dimmed" display="block">
                    {formatPlanSpecs(plan)} · teče lokalno
                  </Text>
                </Text>
              ) : (
                <Text>{d.planId}</Text>
              )}
            </Info>
          )}
          <Info label="Ustvarjena">
            <Text>{formatDate(d.createdAt)}</Text>
          </Info>
        </SimpleGrid>

        {d.source.type === 'image' && (
          <Text size="sm" c="dimmed" mt="md">
            Vrata {d.hostPort} na {d.hostId !== null ? 'Docker strežniku' : 'strežniku'} → vrata {d.source.containerPort} v
            kontejnerju
          </Text>
        )}

        {env.length > 0 && (
          <Table mt="md" withTableBorder ff="monospace" fz="sm">
            <Table.Thead>
              <Table.Tr>
                <Table.Th>Spremenljivka</Table.Th>
                <Table.Th>Vrednost</Table.Th>
              </Table.Tr>
            </Table.Thead>
            <Table.Tbody>
              {env.map(([k, v]) => (
                <Table.Tr key={k}>
                  <Table.Td>{k}</Table.Td>
                  <Table.Td>{v}</Table.Td>
                </Table.Tr>
              ))}
            </Table.Tbody>
          </Table>
        )}
      </Card>

      <LogViewer deploymentId={d.id} />

      <Modal opened={confirming} onClose={close} title="Izbriši namestitev">
        <Stack>
          <Text>
            Ali res želite izbrisati namestitev <b>{d.name}</b>? Kontejner bo ustavljen in odstranjen.
          </Text>
          {remove.error && <Alert color="red">{busyOr(remove.error, 'Brisanje ni uspelo.')}</Alert>}
          <Group justify="flex-end">
            <Button variant="default" onClick={close}>
              Prekliči
            </Button>
            <Button
              color="red"
              loading={remove.isPending}
              onClick={() => remove.mutate(undefined, { onSuccess: () => navigate(`/projects/${d.projectId}`) })}
            >
              Izbriši
            </Button>
          </Group>
        </Stack>
      </Modal>
    </Stack>
  );
}

function Info({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div>
      <Text size="xs" c="dimmed" tt="uppercase" fw={600} mb={4}>
        {label}
      </Text>
      {children}
    </div>
  );
}

function busyOr(err: Error, fallback: string) {
  return isApiError(err, 409) ? 'Namestitev je trenutno zasedena. Poskusite čez trenutek.' : fallback;
}
