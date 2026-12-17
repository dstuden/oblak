import { Accordion, Alert, Badge, Button, Card, Container, Group, List, SimpleGrid, Skeleton, Stack, Text, Title } from '@mantine/core';
import { Link } from 'react-router';
import { useMe } from '../api/auth';
import { useHostPlans } from '../api/hosts';
import { formatHostPlanSpecs, formatPrice } from '../format';

const RECOMMENDED = 'host-m';

// Prices are per Docker host (ADR-0006, ADR-0008): Deployments on a host cost
// nothing extra.
export function PricingPage() {
  const { data: user } = useMe();
  const plans = useHostPlans();

  return (
    <Container size="lg" py={64}>
      <Stack align="center" gap="xs" mb={48} ta="center">
        <Title order={1}>Pregledne cene, brez presenečenj</Title>
        <Text size="lg" c="dimmed" maw={640}>
          Izberete velikost svojega Docker strežnika s fiksno mesečno ceno v evrih. Na njem poženete poljubno število
          namestitev, brez doplačil.
        </Text>
      </Stack>

      <SimpleGrid cols={{ base: 1, md: 3 }} spacing="lg">
        {plans.isPending && [0, 1, 2].map((i) => <Skeleton key={i} h={340} radius="md" />)}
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
                <Title order={3}>Strežnik {p.name}</Title>
                {recommended && <Badge>Priporočeno</Badge>}
              </Group>
              <Group align="baseline" gap={6} mt="md">
                <Text fz={40} fw={700} lh={1}>
                  {formatPrice(p.priceEurCents)}
                </Text>
                <Text c="dimmed">/ mesec</Text>
              </Group>
              <Text size="sm" c="dimmed" mt={4}>
                {formatHostPlanSpecs(p)}
              </Text>
              <List spacing="xs" size="sm" mt="lg" icon="✓">
                <List.Item>Lasten virtualni strežnik, samo za vas</List.Item>
                <List.Item>Poljubno število namestitev, do zmogljivosti strežnika</List.Item>
                <List.Item>Poljubna Docker slika in okoljske spremenljivke</List.Item>
                <List.Item>Dnevnik in nadzor stanja v živo</List.Item>
              </List>
              <Button
                fullWidth
                mt="xl"
                variant={recommended ? 'filled' : 'default'}
                component={Link}
                to={user ? '/hosts' : '/register'}
              >
                {user ? 'Ustvari Docker strežnik' : 'Začnite s strežnikom ' + p.name}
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
            Seštejemo cene paketov vseh vaših Docker strežnikov, ki delujejo. Namestitve na strežniku ne stanejo nič
            dodatno. Ocenjen mesečni strošek vidite na svojem profilu.
          </Accordion.Panel>
        </Accordion.Item>
        <Accordion.Item value="stopped">
          <Accordion.Control>Ali plačam tudi ustavljen strežnik?</Accordion.Control>
          <Accordion.Panel>Ne. Ustavljeni strežniki in strežniki z napako ne štejejo v mesečni strošek.</Accordion.Panel>
        </Accordion.Item>
        <Accordion.Item value="change">
          <Accordion.Control>Ali lahko povečam strežnik?</Accordion.Control>
          <Accordion.Panel>
            Zaenkrat ne. Ustvarite nov strežnik z večjim paketom in nanj namestite svoje aplikacije.
          </Accordion.Panel>
        </Accordion.Item>
        <Accordion.Item value="limits">
          <Accordion.Control>Kaj pomenijo vCPU, RAM in disk?</Accordion.Control>
          <Accordion.Panel>
            To je velikost vašega strežnika. Vse namestitve na njem si delijo te vire, zato za več aplikacij izberite
            večji paket.
          </Accordion.Panel>
        </Accordion.Item>
      </Accordion>
    </Container>
  );
}
