import { Alert, Anchor, Breadcrumbs, Button, Card, Group, NumberInput, Stack, Tabs, Text, TextInput, Title } from '@mantine/core';
import { useEffect, useState, type FormEvent } from 'react';
import { Link, useNavigate, useParams } from 'react-router';
import { isApiError } from '../api/client';
import { useCreateDeployment } from '../api/deployments';
import { canTakeDeployments, useHosts } from '../api/hosts';
import { useProject } from '../api/projects';
import { ENV_KEY_PATTERN, EnvEditor, type EnvRow } from '../components/EnvEditor';
import {
  HostChoice,
  isHostChoiceComplete,
  newHostChoice,
  toTarget,
  type HostChoiceValue,
} from '../components/HostChoice';
import { monoInput } from '../styles';

export function NewDeploymentPage() {
  const projectId = Number(useParams().id);
  const project = useProject(projectId);
  const create = useCreateDeployment(projectId);
  const navigate = useNavigate();

  const [name, setName] = useState('');
  const [host, setHost] = useState<HostChoiceValue | null>(null);
  const [image, setImage] = useState('');
  const [containerPort, setContainerPort] = useState<number | string>(80);
  const [env, setEnv] = useState<EnvRow[]>([]);

  const filledEnv = env.filter((r) => r.key !== '' || r.value !== '');
  const envValid = filledEnv.every((r) => ENV_KEY_PATTERN.test(r.key));
  const portValid = typeof containerPort === 'number' && containerPort >= 1 && containerPort <= 65535;
  const canSubmit =
    name.trim() !== '' && image.trim() !== '' && portValid && envValid && host !== null && isHostChoiceComplete(host);

  // Default: the first running (or provisioning) Docker host; a new one if there's none.
  const hosts = useHosts();
  useEffect(() => {
    if (host !== null || !hosts.data) return;
    const first = hosts.data.find(canTakeDeployments);
    setHost(first ? { mode: 'existing', hostId: first.id } : newHostChoice);
  }, [host, hosts.data]);

  function handleSubmit(e: FormEvent) {
    e.preventDefault();
    if (host === null) return;
    create.mutate(
      {
        name,
        ...toTarget(host),
        source: {
          type: 'image',
          image: image.trim(),
          containerPort: containerPort as number,
          env: Object.fromEntries(filledEnv.map((r) => [r.key, r.value])),
        },
      },
      { onSuccess: (d) => navigate(`/deployments/${d.id}`) },
    );
  }

  return (
    <Stack maw={860}>
      <Breadcrumbs>
        <Anchor component={Link} to="/projects">
          Projekti
        </Anchor>
        <Anchor component={Link} to={`/projects/${projectId}`}>
          {project.data?.name ?? '…'}
        </Anchor>
        <Text>Nova namestitev</Text>
      </Breadcrumbs>
      <Title order={2}>Nova namestitev</Title>

      <form onSubmit={handleSubmit}>
        <Stack>
          {create.error && <Alert color="red">{createErrorMessage(create.error)}</Alert>}

          <Card withBorder>
            <Stack>
              <TextInput
                label="Ime namestitve"
                placeholder="npr. spletna-stran"
                required
                maxLength={64}
                value={name}
                onChange={(e) => setName(e.currentTarget.value)}
              />
            </Stack>
          </Card>

          <Card withBorder>{host !== null && <HostChoice value={host} onChange={setHost} />}</Card>

          <Card withBorder>
            <Tabs defaultValue="image">
              <Tabs.List mb="md">
                <Tabs.Tab value="image">Docker slika</Tabs.Tab>
                {/* Milestone 6 adds a "Compose datoteka" tab here. */}
              </Tabs.List>
              <Tabs.Panel value="image">
                <Stack>
                  <Group grow align="flex-start">
                    <TextInput
                      label="Slika"
                      description="Ime slike iz Docker Huba ali drugega registra"
                      placeholder="nginx:latest"
                      styles={monoInput}
                      required
                      value={image}
                      onChange={(e) => setImage(e.currentTarget.value)}
                    />
                    <NumberInput
                      label="Vrata v kontejnerju"
                      description="Vrata, na katerih posluša aplikacija"
                      required
                      min={1}
                      max={65535}
                      allowDecimal={false}
                      value={containerPort}
                      onChange={setContainerPort}
                    />
                  </Group>
                  <EnvEditor rows={env} onChange={setEnv} />
                </Stack>
              </Tabs.Panel>
            </Tabs>
          </Card>

          <Group justify="flex-end">
            <Button variant="default" component={Link} to={`/projects/${projectId}`}>
              Prekliči
            </Button>
            <Button type="submit" disabled={!canSubmit} loading={create.isPending}>
              Namesti
            </Button>
          </Group>
        </Stack>
      </form>
    </Stack>
  );
}

function createErrorMessage(err: Error) {
  if (isApiError(err, 409)) return 'Namestitev s tem imenom v tem projektu že obstaja.';
  if (isApiError(err, 503)) return 'Ni več prostih vrat za nove namestitve.';
  if (isApiError(err, 400)) return `Neveljaven vnos: ${err.message}`;
  return 'Namestitve ni bilo mogoče ustvariti.';
}
