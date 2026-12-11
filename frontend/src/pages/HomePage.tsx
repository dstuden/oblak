import { Alert, Badge, Card, Group, Loader, Stack, Text, Title } from '@mantine/core';
import { useHealth } from '../api/health';

export function HomePage() {
  const health = useHealth();

  return (
    <Stack maw={640}>
      <Title order={2}>Dobrodošli v Oblaku</Title>
      <Text c="dimmed">Preprosta slovenska oblačna platforma za zagon vaših aplikacij.</Text>

      <Card withBorder>
        <Group justify="space-between">
          <Text fw={500}>Stanje strežnika</Text>
          {health.isPending && <Loader size="sm" />}
          {health.data && (
            <Group gap="xs">
              <Badge color="green">deluje</Badge>
              <Badge variant="light">{health.data.runtime === 'fake' ? 'testni način' : 'Docker'}</Badge>
            </Group>
          )}
        </Group>
        {health.isError && (
          <Alert color="red" mt="sm">
            Strežnik ni dosegljiv: {health.error.message}
          </Alert>
        )}
      </Card>
    </Stack>
  );
}
