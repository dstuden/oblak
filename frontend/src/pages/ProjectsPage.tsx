import { Alert, Button, Card, Group, Loader, SimpleGrid, Stack, Text, Title } from '@mantine/core';
import { useDisclosure } from '@mantine/hooks';
import { Link } from 'react-router';
import { useProjects } from '../api/projects';
import { CreateProjectModal } from '../components/CreateProjectModal';
import { formatDate } from '../format';

export function ProjectsPage() {
  const projects = useProjects();
  const [creating, { open, close }] = useDisclosure(false);

  return (
    <Stack>
      <Group justify="space-between">
        <Title order={2}>Projekti</Title>
        <Button onClick={open}>Nov projekt</Button>
      </Group>

      {projects.isPending && <Loader />}
      {projects.isError && <Alert color="red">Projektov ni bilo mogoče naložiti.</Alert>}

      {projects.data?.length === 0 && (
        <Card withBorder p="xl">
          <Stack align="center" gap="xs">
            <Text fw={500}>Še nimate nobenega projekta</Text>
            <Text c="dimmed" size="sm" ta="center">
              Projekt združuje vaše namestitve, npr. spletno stran in njeno podatkovno bazo.
            </Text>
            <Button mt="sm" onClick={open}>
              Ustvari prvi projekt
            </Button>
          </Stack>
        </Card>
      )}

      {projects.data && projects.data.length > 0 && (
        <SimpleGrid cols={{ base: 1, sm: 2, lg: 3 }}>
          {projects.data.map((p) => (
            <Card key={p.id} withBorder component={Link} to={`/projects/${p.id}`}>
              <Text fw={600}>{p.name}</Text>
              <Text size="sm" c="dimmed">
                Ustvarjen {formatDate(p.createdAt)}
              </Text>
            </Card>
          ))}
        </SimpleGrid>
      )}

      <CreateProjectModal opened={creating} onClose={close} />
    </Stack>
  );
}
