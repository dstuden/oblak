import { Accordion, Alert, Badge, Button, Card, Container, Group, List, SimpleGrid, Skeleton, Stack, Text, Title } from '@mantine/core';
import { Link } from 'react-router';
import { useMe } from '../api/auth';
import { usePlans } from '../api/deployments';
import { formatPlanSpecs, formatPrice } from '../format';

const RECOMMENDED = 'standard';

export function PricingPage() {
  const { data: user } = useMe();
  const plans = usePlans();

  return (
    <Container size="lg" py={64}>
      <Stack align="center" gap="xs" mb={48} ta="center">
        <Title order={1}>Pregledne cene, brez presenečenj</Title>
        <Text size="lg" c="dimmed" maw={640}>
          Vsaka namestitev ima svoj paket s fiksno mesečno ceno v evrih. Plačate samo namestitve, ki delujejo.
        </Text>
      </Stack>

      <SimpleGrid cols={{ base: 1, md: 3 }} spacing="lg">
        {plans.isPending &&
          [0, 1, 2].map((i) => <Skeleton key={i} h={340} radius="md" />)}
        {plans.data?.map((p) => {
          const recommended = p.id === RECOMMENDED;
          return (
            <Card
              key={p.id}
              withBorder
              radius="md"
              p="xl"
              shadow={recommended ? 'md' : undefined}
              style={recommended ? { borderColor: 'var(--mantine-color-blue-6)', borderWidth: 2 } : undefined}
            >
              <Group justify="space-between">
                <Title order={3}>{p.name}</Title>
                {recommended && <Badge>Priporočeno</Badge>}
              </Group>
              <Group align="baseline" gap={6} mt="md">
                <Text fz={40} fw={700} lh={1}>
                  {formatPrice(p.priceEurCents)}
                </Text>
                <Text c="dimmed">/ mesec</Text>
              </Group>
              <Text size="sm" c="dimmed" mt={4}>
                {formatPlanSpecs(p)}
              </Text>
              <List spacing="xs" size="sm" mt="lg" icon="✓">
                <List.Item>Poljubna Docker slika</List.Item>
                <List.Item>Lastne okoljske spremenljivke</List.Item>
                <List.Item>Dnevnik in nadzor stanja v živo</List.Item>
                <List.Item>Zagon, ustavitev in ponovni zagon v enem kliku</List.Item>
              </List>
              <Button
                fullWidth
                mt="xl"
                variant={recommended ? 'filled' : 'default'}
                component={Link}
                to={user ? '/projects' : '/register'}
              >
                {user ? 'Ustvari namestitev' : 'Začnite s paketom ' + p.name}
              </Button>
            </Card>
          );
        })}
      </SimpleGrid>
      {plans.isError && <Alert color="red">Paketov ni bilo mogoče naložiti.</Alert>}

      <Alert color="gray" mt="xl" title="Študentski demo">
        Cene so informativne. Oblak je študentski projekt, zato plačila niso omogočena.
      </Alert>

      <Title order={2} mt={64} mb="md" ta="center">
        Pogosta vprašanja o cenah
      </Title>
      <Accordion variant="separated" maw={760} mx="auto">
        <Accordion.Item value="billing">
          <Accordion.Control>Kako se izračuna mesečni strošek?</Accordion.Control>
          <Accordion.Panel>
            Seštejemo cene paketov vseh namestitev, ki delujejo. Ocenjen mesečni strošek vidite na svojem profilu.
          </Accordion.Panel>
        </Accordion.Item>
        <Accordion.Item value="stopped">
          <Accordion.Control>Ali plačam tudi ustavljene namestitve?</Accordion.Control>
          <Accordion.Panel>
            Ne. Ustavljene namestitve in namestitve z napako ne štejejo v mesečni strošek.
          </Accordion.Panel>
        </Accordion.Item>
        <Accordion.Item value="change">
          <Accordion.Control>Ali lahko zamenjam paket?</Accordion.Control>
          <Accordion.Panel>
            Namestitve po ustvarjanju ni mogoče spreminjati. Izbrišite jo in ustvarite novo z drugim paketom.
          </Accordion.Panel>
        </Accordion.Item>
        <Accordion.Item value="limits">
          <Accordion.Control>Kaj pomenita CPU in RAM v paketu?</Accordion.Control>
          <Accordion.Panel>
            To sta zgornji meji, ki ju namestitev lahko porabi. Če aplikacija potrebuje več pomnilnika, izberite večji
            paket.
          </Accordion.Panel>
        </Accordion.Item>
      </Accordion>
    </Container>
  );
}
