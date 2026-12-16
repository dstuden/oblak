import { Alert, Badge, Button, Card, Group, Loader, Modal, PasswordInput, SimpleGrid, Stack, Text, Title } from '@mantine/core';
import { useDisclosure } from '@mantine/hooks';
import { useState, type FormEvent, type ReactNode } from 'react';
import { useNavigate } from 'react-router';
import { isApiError } from '../api/client';
import { useDeleteMe, useProfile, type Profile } from '../api/users';
import { formatDate, formatPrice } from '../format';

export function ProfilePage() {
  const profile = useProfile();

  if (profile.isPending) return <Loader />;
  if (profile.isError) return <Alert color="red">Profila ni bilo mogoče naložiti.</Alert>;
  return <ProfileView p={profile.data} />;
}

function ProfileView({ p }: { p: Profile }) {
  const [deleting, { open, close }] = useDisclosure(false);

  return (
    <Stack maw={860}>
      <Title order={2}>Profil</Title>

      <Card withBorder>
        <SimpleGrid cols={{ base: 1, sm: 3 }}>
          <Info label="E-naslov">
            <Text>{p.email}</Text>
          </Info>
          <Info label="Vloga">
            {p.isAdmin ? <Badge color="grape">skrbnik</Badge> : <Badge variant="light">uporabnik</Badge>}
          </Info>
          <Info label="Član od">
            <Text>{formatDate(p.createdAt)}</Text>
          </Info>
        </SimpleGrid>
      </Card>

      <SimpleGrid cols={{ base: 2, sm: 3, md: 5 }}>
        <Stat label="Projekti" value={p.usage.projects} />
        <Stat label="Namestitve" value={p.usage.deployments} />
        <Stat label="Delujoče" value={p.usage.running} />
        <Stat label="Docker strežniki" value={p.usage.hosts} hint={`Delujoči: ${p.usage.runningHosts}`} />
        <Stat
          label="Ocenjen mesečni strošek"
          value={formatPrice(p.usage.monthlyCostEurCents)}
          hint="Seštevek paketov delujočih namestitev in strežnikov"
        />
      </SimpleGrid>

      <Card withBorder style={{ borderColor: 'var(--mantine-color-red-3)' }}>
        <Group justify="space-between" wrap="nowrap">
          <div>
            <Text fw={600}>Izbriši uporabniški račun</Text>
            <Text size="sm" c="dimmed">
              {p.isAdmin
                ? 'Skrbniškega računa ni mogoče izbrisati.'
                : 'Trajno izbriše vaš uporabniški račun ter vse projekte, namestitve in Docker strežnike.'}
            </Text>
          </div>
          <Button color="red" variant="light" disabled={p.isAdmin} onClick={open}>
            Izbriši
          </Button>
        </Group>
      </Card>

      <DeleteUserModal opened={deleting} onClose={close} p={p} />
    </Stack>
  );
}

function DeleteUserModal({ opened, onClose, p }: { opened: boolean; onClose: () => void; p: Profile }) {
  const [password, setPassword] = useState('');
  const remove = useDeleteMe();
  const navigate = useNavigate();

  function close() {
    setPassword('');
    remove.reset();
    onClose();
  }

  function handleSubmit(e: FormEvent) {
    e.preventDefault();
    remove.mutate(password, { onSuccess: () => navigate('/', { replace: true }) });
  }

  return (
    <Modal opened={opened} onClose={close} title="Izbriši uporabniški račun">
      <form onSubmit={handleSubmit}>
        <Stack>
          <Text>
            Uporabniški račun <b>{p.email}</b> bo trajno izbrisan. Tega dejanja ni mogoče razveljaviti.
          </Text>
          {(p.usage.projects > 0 || p.usage.deployments > 0 || p.usage.hosts > 0) && (
            <Alert color="red" variant="light">
              Izbrisani bodo tudi vsi vaši projekti ({p.usage.projects}), namestitve ({p.usage.deployments}) in Docker
              strežniki ({p.usage.hosts}) z vsemi podatki na njih. Delujoče namestitve bodo ustavljene.
            </Alert>
          )}
          {remove.error && <Alert color="red">{deleteErrorMessage(remove.error)}</Alert>}
          <PasswordInput
            label="Za potrditev vnesite geslo"
            required
            data-autofocus
            value={password}
            onChange={(e) => setPassword(e.currentTarget.value)}
          />
          <Group justify="flex-end">
            <Button variant="default" onClick={close}>
              Prekliči
            </Button>
            <Button type="submit" color="red" loading={remove.isPending} disabled={password === ''}>
              Trajno izbriši
            </Button>
          </Group>
        </Stack>
      </form>
    </Modal>
  );
}

function deleteErrorMessage(err: Error) {
  if (isApiError(err, 403)) return 'Napačno geslo.';
  if (isApiError(err, 409)) return 'Ena od namestitev ali Docker strežnikov se še pripravlja. Poskusite čez trenutek.';
  return 'Brisanje ni uspelo.';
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

function Stat({ label, value, hint }: { label: string; value: ReactNode; hint?: string }) {
  return (
    <Card withBorder>
      <Text size="xs" c="dimmed" tt="uppercase" fw={600}>
        {label}
      </Text>
      <Text fz={28} fw={700} mt={4}>
        {value}
      </Text>
      {hint && (
        <Text size="xs" c="dimmed">
          {hint}
        </Text>
      )}
    </Card>
  );
}
