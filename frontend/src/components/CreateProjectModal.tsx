import { Alert, Button, Group, Modal, Stack, TextInput } from '@mantine/core';
import { useState, type FormEvent } from 'react';
import { useNavigate } from 'react-router';
import { ApiError } from '../api/client';
import { useCreateProject } from '../api/projects';

interface Props {
  opened: boolean;
  onClose: () => void;
}

export function CreateProjectModal({ opened, onClose }: Props) {
  const [name, setName] = useState('');
  const create = useCreateProject();
  const navigate = useNavigate();

  function close() {
    setName('');
    create.reset();
    onClose();
  }

  function handleSubmit(e: FormEvent) {
    e.preventDefault();
    create.mutate(name, {
      onSuccess: (project) => {
        close();
        navigate(`/projects/${project.id}`);
      },
    });
  }

  return (
    <Modal opened={opened} onClose={close} title="Nov projekt">
      <form onSubmit={handleSubmit}>
        <Stack>
          {create.error && <Alert color="red">{createErrorMessage(create.error)}</Alert>}
          <TextInput
            label="Ime projekta"
            placeholder="npr. Spletna trgovina"
            required
            maxLength={64}
            data-autofocus
            value={name}
            onChange={(e) => setName(e.currentTarget.value)}
          />
          <Group justify="flex-end">
            <Button variant="default" onClick={close}>
              Prekliči
            </Button>
            <Button type="submit" loading={create.isPending}>
              Ustvari
            </Button>
          </Group>
        </Stack>
      </form>
    </Modal>
  );
}

function createErrorMessage(err: Error) {
  if (err instanceof ApiError) {
    if (err.status === 409) return 'Projekt s tem imenom že obstaja.';
    if (err.status === 400) return 'Vnesite ime projekta (največ 64 znakov).';
  }
  return 'Projekta ni bilo mogoče ustvariti.';
}
