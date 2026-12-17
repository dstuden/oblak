import { Badge, Box, Button, Card, Container, Group, SimpleGrid, Stack, Text, ThemeIcon, Title } from '@mantine/core';
import { Link } from 'react-router';
import { useMe } from '../api/auth';
import type { DeploymentStatus } from '../api/deployments';
import { StatusBadge } from '../components/StatusBadge';

const features = [
  { icon: '🚀', title: 'V nekaj klikih', text: 'Vpišite ime Docker slike in vrata. Oblak poskrbi za prenos, zagon in naslov.' },
  { icon: '💶', title: 'Pregledne cene', text: 'Fiksna mesečna cena v evrih za vsak paket. Brez zapletenih cenikov in presenečenj na računu.' },
  { icon: '🇸🇮', title: 'Podatki v Sloveniji', text: 'Infrastruktura v Sloveniji in skladnost z GDPR, za podjetja in javne zavode.' },
  { icon: '💬', title: 'V slovenščini', text: 'Nadzorna plošča in dokumentacija v slovenskem jeziku, brez dolgega uvajanja.' },
  { icon: '📦', title: 'Docker kontejnerji', text: 'Zaženite katerokoli sliko iz Docker Huba: spletni strežnik, podatkovno bazo ali svojo aplikacijo.' },
  { icon: '📈', title: 'Raste z vami', text: 'Začnite z enim kontejnerjem in dodajajte projekte, ko vaše aplikacije rastejo.' },
];

const steps = [
  { title: 'Ustvarite uporabniški račun', text: 'Registracija vzame manj kot minuto.' },
  { title: 'Ustvarite projekt', text: 'Projekt združuje namestitve, ki spadajo skupaj.' },
  { title: 'Zaženite namestitev', text: 'Izberite sliko in svoj Docker strežnik. Aplikacija se zažene v nekaj trenutkih.' },
];

const comingSoon = [
  { title: 'Compose datoteke', text: 'Več kontejnerjev skupaj z eno datoteko.' },
  { title: 'Virtualni strežniki', text: 'Strežniki iz pripravljenih predlog.' },
  { title: 'Kubernetes', text: 'Upravljan Kubernetes brez lastne namestitve.' },
  { title: 'Ekipe in vloge', text: 'Več uporabnikov znotraj podjetja.' },
];

// Illustration only: not real data.
const preview: { name: string; image: string; status: DeploymentStatus }[] = [
  { name: 'spletna-stran', image: 'nginx:alpine', status: 'running' },
  { name: 'blog', image: 'ghost:5', status: 'running' },
  { name: 'baza', image: 'postgres:17', status: 'pending' },
];

export function LandingPage() {
  const { data: user } = useMe();
  const startTo = user ? '/projects' : '/register';

  return (
    <>
      <Box bg="blue.0" py={80}>
        <Container size="lg">
          <SimpleGrid cols={{ base: 1, md: 2 }} spacing={48} style={{ alignItems: 'center' }}>
            <Stack gap="lg">
              <Badge variant="light" size="lg" w="fit-content">
                Slovenska oblačna platforma
              </Badge>
              <Title order={1} fz={{ base: 36, sm: 48 }} lh={1.1}>
                Vaše aplikacije v oblaku, ki govori slovensko
              </Title>
              <Text size="lg" c="dimmed">
                Zaženite Docker kontejner v nekaj klikih. Pregledne cene v evrih, vmesnik in dokumentacija v
                slovenščini, podatki pa ostanejo v Sloveniji.
              </Text>
              <Group>
                <Button size="md" component={Link} to={startTo}>
                  {user ? 'Na nadzorno ploščo' : 'Začnite zdaj'}
                </Button>
                <Button size="md" variant="default" component={Link} to="/pricing">
                  Oglejte si cenik
                </Button>
              </Group>
            </Stack>

            <Card withBorder shadow="md" radius="md" p="lg" aria-hidden>
              <Text fw={600} mb="sm">
                Spletna trgovina
              </Text>
              <Stack gap="xs">
                {preview.map((d) => (
                  <Group key={d.name} justify="space-between" p="sm" bg="gray.0" style={{ borderRadius: 8 }}>
                    <div>
                      <Text fw={500} size="sm">
                        {d.name}
                      </Text>
                      <Text size="xs" c="dimmed" ff="monospace">
                        {d.image}
                      </Text>
                    </div>
                    <StatusBadge status={d.status} />
                  </Group>
                ))}
              </Stack>
            </Card>
          </SimpleGrid>
        </Container>
      </Box>

      <Container size="lg" py={64}>
        <Title order={2} ta="center" mb="xs">
          Zakaj Oblak?
        </Title>
        <Text c="dimmed" ta="center" mb={40}>
          Preprostost klasičnega gostovanja in prilagodljivost javnega oblaka.
        </Text>
        <SimpleGrid cols={{ base: 1, sm: 2, md: 3 }} spacing="lg">
          {features.map((f) => (
            <Card key={f.title} withBorder radius="md" p="lg">
              <ThemeIcon variant="light" size={44} radius="md" fz={22}>
                {f.icon}
              </ThemeIcon>
              <Text fw={600} mt="md">
                {f.title}
              </Text>
              <Text size="sm" c="dimmed" mt={4}>
                {f.text}
              </Text>
            </Card>
          ))}
        </SimpleGrid>
      </Container>

      <Box bg="gray.0" py={64}>
        <Container size="lg">
          <Title order={2} ta="center" mb={40}>
            Kako deluje
          </Title>
          <SimpleGrid cols={{ base: 1, md: 3 }} spacing="lg">
            {steps.map((s, i) => (
              <Stack key={s.title} align="center" gap="xs" ta="center">
                <ThemeIcon size={48} radius="xl" fz="lg" fw={700}>
                  {i + 1}
                </ThemeIcon>
                <Text fw={600}>{s.title}</Text>
                <Text size="sm" c="dimmed">
                  {s.text}
                </Text>
              </Stack>
            ))}
          </SimpleGrid>
        </Container>
      </Box>

      <Container size="lg" py={64}>
        <Title order={2} ta="center" mb={40}>
          Kmalu
        </Title>
        <SimpleGrid cols={{ base: 1, sm: 2, md: 4 }} spacing="lg">
          {comingSoon.map((c) => (
            <Card key={c.title} withBorder radius="md" p="lg" bg="gray.0">
              <Group justify="space-between" mb={4}>
                <Text fw={600}>{c.title}</Text>
                <Badge variant="outline" color="gray" size="sm">
                  kmalu
                </Badge>
              </Group>
              <Text size="sm" c="dimmed">
                {c.text}
              </Text>
            </Card>
          ))}
        </SimpleGrid>
      </Container>

      <Container size="md">
        <Card radius="lg" p={40} bg="blue.6" c="white" ta="center">
          <Title order={2}>Pripravljeni na prvo namestitev?</Title>
          <Text mt="xs" opacity={0.9}>
            Ustvarite projekt in zaženite svojo prvo aplikacijo v nekaj minutah.
          </Text>
          <Group justify="center" mt="lg">
            <Button size="md" variant="white" component={Link} to={startTo}>
              {user ? 'Na nadzorno ploščo' : 'Ustvarite uporabniški račun'}
            </Button>
          </Group>
        </Card>
      </Container>
    </>
  );
}
