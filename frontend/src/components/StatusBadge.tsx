import { Badge, Loader } from '@mantine/core';
import type { DeploymentStatus } from '../api/deployments';

// Labels follow the Slovenian UI terms in GLOSSARY.md.
const statuses: Record<DeploymentStatus, { label: string; color: string }> = {
  pending: { label: 'v pripravi', color: 'blue' },
  running: { label: 'deluje', color: 'green' },
  stopped: { label: 'ustavljena', color: 'gray' },
  failed: { label: 'napaka', color: 'red' },
};

export function StatusBadge({ status }: { status: DeploymentStatus }) {
  const { label, color } = statuses[status];
  return (
    <Badge
      color={color}
      variant="light"
      leftSection={status === 'pending' ? <Loader size={10} color={color} /> : undefined}
    >
      {label}
    </Badge>
  );
}
