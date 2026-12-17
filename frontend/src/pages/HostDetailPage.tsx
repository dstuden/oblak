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
  Tooltip,
} from '@mantine/core';
import { useDisclosure } from '@mantine/hooks';
import type { ReactNode } from 'react';
import { Link, useNavigate, useParams } from 'react-router';
import { isApiError } from '../api/client';
import {
  isBusy,
  useDeleteHost,
  useHost,
  useHostAction,
  useHostDeployments,
  useHostPlans,
  type Host,
} from '../api/hosts';
import { useProjects } from '../api/projects';
import { HostStatusBadge } from '../components/HostStatusBadge';
import { StatusBadge } from '../components/StatusBadge';
import { deploymentUrl, formatDate, formatHostPlanSpecs, formatPrice, sourceLabel } from '../format';

export function HostDetailPage() {
  const id = Number(useParams().id);
  const host = useHost(id);

  if (host.isPending) return <Loader />;
  if (host.isError) {
    const notFound = isApiError(host.error, 404);
    return (
      <Alert color={notFound ? 'gray' : 'red'} title={notFound ? 'Docker strežnik ne obstaja' : 'Napaka'}>
        {notFound
          ? 'Ta Docker strežnik ne obstaja (več) ali do njega nimate dostopa.'
          : 'Docker strežnika ni bilo mogoče naložiti.'}{' '}
        <Anchor component={Link} to="/hosts" inherit>
          Nazaj na Docker strežnike
        </Anchor>
      </Alert>
    );
  }
  return <HostView h={host.data} />;
}

function HostView({ h }: { h: Host }) {
  const plan = useHostPlans().data?.find((p) => p.id === h.planId);
  const action = useHostAction(h);
  const remove = useDeleteHost(h);
  const navigate = useNavigate();
  const [confirming, { open, close }] = useDisclosure(false);
  const deployments = useHostDeployments(h.id).data;
  const hasDeployments = (deployments?.length ?? 0) > 0;

  const busy = isBusy(h.status) || action.isPending;

  return (
    <Stack>
      <Breadcrumbs>
        <Anchor component={Link} to="/hosts">
          Docker strežniki
        </Anchor>
        <Text>{h.name}</Text>
      </Breadcrumbs>

      <Group justify="space-between">
        <Group gap="sm">
          <Title order={2}>{h.name}</Title>
          <HostStatusBadge status={h.status} />
        </Group>
        <Group gap="xs">
          {(h.status === 'stopped' || h.status === 'failed') && (
            <Button disabled={busy} loading={action.isPending && action.variables === 'start'} onClick={() => action.mutate('start')}>
              Zaženi
            </Button>
          )}
          {h.status === 'running' && (
            <>
              <Button
                variant="default"
                disabled={busy}
                loading={action.isPending && action.variables === 'reboot'}
                onClick={() => action.mutate('reboot')}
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
          <Tooltip
            label="Najprej izbrišite namestitve na tem strežniku."
            disabled={!hasDeployments}
            withArrow
          >
            {/* data-disabled, not disabled: a disabled button gets no hover, so the tooltip wouldn't show. */}
            <Button
              color="red"
              variant="light"
              disabled={busy}
              data-disabled={hasDeployments || undefined}
              onClick={(e) => (hasDeployments ? e.preventDefault() : open())}
            >
              Izbriši
            </Button>
          </Tooltip>
        </Group>
      </Group>

      {action.error && (
        <Alert color="red" withCloseButton onClose={() => action.reset()}>
          {actionErrorMessage(action.error)}
        </Alert>
      )}
      {h.status === 'provisioning' && (
        <Alert color="blue">
          Strežnik se pripravlja: ustvarjamo virtualni strežnik, ga zaženemo in počakamo, da se zažene. To lahko traja
          nekaj minut.
        </Alert>
      )}
      {h.status === 'deleting' && <Alert color="orange">Strežnik in vsi podatki na njem se brišejo …</Alert>}
      {h.status === 'failed' && h.error && (
        <Alert color="red" title="Strežnik ne deluje">
          <Text size="sm" ff="monospace">
            {h.error}
          </Text>
          <Text size="sm" mt="xs">
            Kliknite »Zaženi« za ponovni poskus ali ga izbrišite.
          </Text>
        </Alert>
      )}

      <Card withBorder>
        <SimpleGrid cols={{ base: 1, sm: 2, md: 3 }}>
          <Info label="IP naslov">{h.ip ? <Code>{h.ip}</Code> : <Text c="dimmed">—</Text>}</Info>
          <Info label="Paket">
            {plan ? (
              <Text>
                {plan.name} · {formatPrice(plan.priceEurCents)}/mesec
                <Text span size="xs" c="dimmed" display="block">
                  {formatHostPlanSpecs(plan)}
                </Text>
              </Text>
            ) : (
              <Text>{h.planId}</Text>
            )}
          </Info>
          <Info label="Ustvarjen">
            <Text>{formatDate(h.createdAt)}</Text>
          </Info>
        </SimpleGrid>
      </Card>

      <HostDeployments host={h} />

      <Modal opened={confirming} onClose={close} title="Izbriši Docker strežnik">
        <Stack>
          <Text>
            Ali res želite izbrisati Docker strežnik <b>{h.name}</b>? Virtualni strežnik in vsi podatki na njem bodo
            trajno izbrisani.
          </Text>
          {remove.error && <Alert color="red">{actionErrorMessage(remove.error)}</Alert>}
          <Group justify="flex-end">
            <Button variant="default" onClick={close}>
              Prekliči
            </Button>
            <Button
              color="red"
              loading={remove.isPending}
              onClick={() => remove.mutate(undefined, { onSuccess: () => navigate('/hosts') })}
            >
              Izbriši
            </Button>
          </Group>
        </Stack>
      </Modal>
    </Stack>
  );
}

function HostDeployments({ host }: { host: Host }) {
  const deployments = useHostDeployments(host.id);
  const projects = useProjects().data ?? [];
  const navigate = useNavigate();

  return (
    <Stack gap="xs">
      <Title order={4}>Namestitve na tem strežniku</Title>
      {deployments.isPending && <Loader size="sm" />}
      {deployments.data?.length === 0 && (
        <Card withBorder>
          <Text size="sm" c="dimmed">
            Na tem strežniku še ni namestitev. Ko ustvarite novo namestitev v kateremkoli projektu, izberite ta strežnik.
          </Text>
        </Card>
      )}
      {deployments.data && deployments.data.length > 0 && (
        <Card withBorder p={0}>
          <Table highlightOnHover verticalSpacing="sm">
            <Table.Thead>
              <Table.Tr>
                <Table.Th>Ime</Table.Th>
                <Table.Th>Stanje</Table.Th>
                <Table.Th>Projekt</Table.Th>
                <Table.Th>Vir</Table.Th>
                <Table.Th>Naslov</Table.Th>
              </Table.Tr>
            </Table.Thead>
            <Table.Tbody>
              {deployments.data.map((d) => {
                const url = deploymentUrl(d, host.ip);
                return (
                  <Table.Tr key={d.id} style={{ cursor: 'pointer' }} onClick={() => navigate(`/deployments/${d.id}`)}>
                    <Table.Td fw={500}>{d.name}</Table.Td>
                    <Table.Td>
                      <StatusBadge status={d.status} />
                    </Table.Td>
                    <Table.Td>{projects.find((p) => p.id === d.projectId)?.name ?? '…'}</Table.Td>
                    <Table.Td ff="monospace" fz="sm">
                      {sourceLabel(d)}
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

function actionErrorMessage(err: Error) {
  if (isApiError(err, 409) && err.message.includes('deployments')) return 'Najprej izbrišite namestitve na tem strežniku.';
  if (isApiError(err, 409)) return 'Strežnik je trenutno zaseden. Poskusite čez trenutek.';
  if (isApiError(err, 502)) return 'Dejanje na strežniku ni uspelo. Poskusite znova.';
  return 'Dejanje ni uspelo.';
}
