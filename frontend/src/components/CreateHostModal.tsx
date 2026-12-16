import { Alert, Button, Group, Modal, Stack, Text, TextInput } from '@mantine/core';
import { useState, type FormEvent } from 'react';
import { useNavigate } from 'react-router';
import { isApiError } from '../api/client';
import { useCreateHost } from '../api/hosts';
import { HostPlanPicker } from './HostPlanPicker';

interface Props {
  opened: boolean;
  onClose: () => void;
}

export function CreateHostModal({ opened, onClose }: Props) {
  const [name, setName] = useState('');
  const [planId, setPlanId] = useState('host-s');
  const create = useCreateHost();
  const navigate = useNavigate();

  function close() {
    setName('');
    setPlanId('host-s');
    create.reset();
    onClose();
  }

  function handleSubmit(e: FormEvent) {
    e.preventDefault();
    create.mutate(
      { name, planId },
      {
        onSuccess: (host) => {
          close();
          navigate(`/hosts/${host.id}`);
        },
      },
    );
  }

  return (
    <Modal opened={opened} onClose={close} title="Nov Docker strežnik" size="xl">
      <form onSubmit={handleSubmit}>
        <Stack>
          <Text size="sm" c="dimmed">
            Ustvarimo vam lasten virtualni strežnik z Dockerjem. Nihče drug ga ne uporablja.
          </Text>
          {create.error && <Alert color="red">{createErrorMessage(create.error)}</Alert>}
          <TextInput
            label="Ime strežnika"
            placeholder="npr. produkcija"
            required
            maxLength={64}
            data-autofocus
            value={name}
            onChange={(e) => setName(e.currentTarget.value)}
          />
          <HostPlanPicker value={planId} onChange={setPlanId} />
          <Group justify="flex-end">
            <Button variant="default" onClick={close}>
              Prekliči
            </Button>
            <Button type="submit" disabled={name.trim() === ''} loading={create.isPending}>
              Ustvari
            </Button>
          </Group>
        </Stack>
      </form>
    </Modal>
  );
}

function createErrorMessage(err: Error) {
  if (isApiError(err, 409)) return 'Docker strežnik s tem imenom že obstaja.';
  if (isApiError(err, 400)) return `Neveljaven vnos: ${err.message}`;
  return 'Docker strežnika ni bilo mogoče ustvariti.';
}
