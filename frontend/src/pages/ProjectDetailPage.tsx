import { Alert, Anchor, Breadcrumbs, Button, Card, Group, Loader, Modal, Stack, Text, Title } from '@mantine/core';
import { useDisclosure } from '@mantine/hooks';
import { Link, useNavigate, useParams } from 'react-router';
import { ApiError } from '../api/client';
import { useDeleteProject, useProject } from '../api/projects';
import { formatDate } from '../format';

export function ProjectDetailPage() {
  const id = Number(useParams().id);
  const project = useProject(id);
  const remove = useDeleteProject();
  const navigate = useNavigate();
  const [confirming, { open, close }] = useDisclosure(false);

  if (project.isPending) return <Loader />;
  if (project.isError) {
    const notFound = project.error instanceof ApiError && project.error.status === 404;
    return (
      <Alert color="red" title={notFound ? 'Projekt ne obstaja' : 'Napaka'}>
        {notFound ? 'Ta projekt ne obstaja ali do njega nimate dostopa.' : 'Projekta ni bilo mogoče naložiti.'}{' '}
        <Anchor component={Link} to="/" inherit>
          Nazaj na projekte
        </Anchor>
      </Alert>
    );
  }

  const p = project.data;

  return (
    <Stack>
      <Breadcrumbs>
        <Anchor component={Link} to="/">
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
        <Button color="red" variant="light" onClick={open}>
          Izbriši projekt
        </Button>
      </Group>

      <Card withBorder p="xl">
        <Stack align="center" gap="xs">
          <Text fw={500}>Namestitve</Text>
          <Text c="dimmed" size="sm">
            Tu boste kmalu lahko zagnali Docker sliko ali Compose datoteko.
          </Text>
        </Stack>
      </Card>

      <Modal opened={confirming} onClose={close} title="Izbriši projekt">
        <Stack>
          <Text>
            Ali res želite izbrisati projekt <b>{p.name}</b>? Tega dejanja ni mogoče razveljaviti.
          </Text>
          {remove.isError && <Alert color="red">Brisanje ni uspelo.</Alert>}
          <Group justify="flex-end">
            <Button variant="default" onClick={close}>
              Prekliči
            </Button>
            <Button
              color="red"
              loading={remove.isPending}
              onClick={() => remove.mutate(p.id, { onSuccess: () => navigate('/', { replace: true }) })}
            >
              Izbriši
            </Button>
          </Group>
        </Stack>
      </Modal>
    </Stack>
  );
}
