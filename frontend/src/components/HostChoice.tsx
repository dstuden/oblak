import { Select, SegmentedControl, Skeleton, Stack, Text, TextInput } from '@mantine/core';
import { canTakeDeployments, useHosts } from '../api/hosts';
import type { HostTarget } from '../api/deployments';
import { HostPlanPicker } from './HostPlanPicker';
import { hostStatusLabel } from './HostStatusBadge';

/** What the form holds while the User chooses; toTarget turns it into the API's shape. */
export type HostChoiceValue =
  | { mode: 'existing'; hostId: number | null }
  | { mode: 'new'; name: string; planId: string };

export const newHostChoice: HostChoiceValue = { mode: 'new', name: '', planId: 'host-s' };

export function isHostChoiceComplete(v: HostChoiceValue): boolean {
  return v.mode === 'existing' ? v.hostId !== null : v.name.trim() !== '';
}

export function toTarget(v: HostChoiceValue): HostTarget {
  return v.mode === 'existing' ? { hostId: v.hostId as number } : { newHost: { name: v.name, planId: v.planId } };
}

interface Props {
  value: HostChoiceValue;
  onChange: (v: HostChoiceValue) => void;
}

/**
 * Where a new Deployment runs (ADR-0008): one of the User's Docker hosts, or a
 * new one created together with the Deployment.
 */
export function HostChoice({ value, onChange }: Props) {
  const hosts = useHosts();
  if (!hosts.data) return <Skeleton h={120} />;

  const usable = hosts.data.filter(canTakeDeployments);
  const options = usable.map((h) => ({
    value: String(h.id),
    label: h.status === 'running' ? h.name : `${h.name} (${hostStatusLabel(h.status)})`,
  }));

  return (
    <Stack gap="sm">
      <div>
        <Text size="sm" fw={500}>
          Docker strežnik
        </Text>
        <Text size="xs" c="dimmed">
          Namestitev teče na enem od vaših Docker strežnikov. Plačate paket strežnika, ne posameznih namestitev.
        </Text>
      </div>
      <SegmentedControl
        value={value.mode}
        onChange={(mode) =>
          onChange(mode === 'existing' ? { mode: 'existing', hostId: usable[0]?.id ?? null } : newHostChoice)
        }
        data={[
          { value: 'existing', label: 'Obstoječi strežnik', disabled: usable.length === 0 },
          { value: 'new', label: 'Nov strežnik' },
        ]}
        w="fit-content"
      />

      {value.mode === 'existing' ? (
        <Select
          label="Strežnik"
          placeholder="Izberite strežnik"
          required
          data={options}
          value={value.hostId === null ? null : String(value.hostId)}
          onChange={(id) => onChange({ mode: 'existing', hostId: id === null ? null : Number(id) })}
          description={
            usable.some((h) => h.id === value.hostId && h.status === 'provisioning')
              ? 'Strežnik se še pripravlja; namestitev se zažene, ko bo pripravljen.'
              : undefined
          }
          allowDeselect={false}
        />
      ) : (
        <>
          <TextInput
            label="Ime novega strežnika"
            placeholder="npr. produkcija"
            required
            maxLength={64}
            value={value.name}
            onChange={(e) => onChange({ ...value, name: e.currentTarget.value })}
            description="Najprej ustvarimo strežnik (nekaj minut), nato se na njem zažene namestitev."
          />
          <HostPlanPicker value={value.planId} onChange={(planId) => onChange({ ...value, planId })} />
        </>
      )}
    </Stack>
  );
}
