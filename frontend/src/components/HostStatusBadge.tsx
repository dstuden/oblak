import { Badge, Loader } from '@mantine/core';
import type { HostStatus } from '../api/hosts';

// Labels follow the Slovenian UI terms in GLOSSARY.md. "Docker strežnik" is
// masculine, so it's "ustavljen", not "ustavljena" as for a Deployment.
const statuses: Record<HostStatus, { label: string; color: string }> = {
  provisioning: { label: 'v pripravi', color: 'blue' },
  running: { label: 'deluje', color: 'green' },
  stopped: { label: 'ustavljen', color: 'gray' },
  failed: { label: 'napaka', color: 'red' },
  deleting: { label: 'v brisanju', color: 'orange' },
};

export function hostStatusLabel(status: HostStatus): string {
  return statuses[status].label;
}

export function HostStatusBadge({ status }: { status: HostStatus }) {
  const { label, color } = statuses[status];
  const busy = status === 'provisioning' || status === 'deleting';
  return (
    <Badge color={color} variant="light" leftSection={busy ? <Loader size={10} color={color} /> : undefined}>
      {label}
    </Badge>
  );
}
