import { Box, Card, Group, Text } from '@mantine/core';
import { useEffect, useRef } from 'react';
import { useDeploymentLogs } from '../api/deployments';

/** The last 200 log lines, refreshed every few seconds, kept scrolled to the bottom. */
export function LogViewer({ deploymentId }: { deploymentId: number }) {
  const logs = useDeploymentLogs(deploymentId);
  const ref = useRef<HTMLPreElement>(null);

  useEffect(() => {
    const el = ref.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, [logs.data]);

  return (
    <Card withBorder p={0}>
      <Group px="md" py="xs" justify="space-between">
        <Text fw={500}>Dnevnik</Text>
        <Text size="xs" c="dimmed">
          zadnjih 200 vrstic · samodejno osveževanje
        </Text>
      </Group>
      <Box
        component="pre"
        ref={ref}
        m={0}
        p="md"
        h={320}
        ff="monospace"
        fz="xs"
        bg="dark.8"
        c="gray.3"
        style={{ overflow: 'auto', whiteSpace: 'pre-wrap', wordBreak: 'break-all' }}
      >
        {logs.isError ? 'Dnevnika ni bilo mogoče naložiti.' : logs.data || 'Ni izpisa.'}
      </Box>
    </Card>
  );
}
