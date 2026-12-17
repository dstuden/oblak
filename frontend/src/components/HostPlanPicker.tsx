import { Group, Radio, SimpleGrid, Skeleton, Text } from '@mantine/core';
import { useHostPlans } from '../api/hosts';
import { formatPrice } from '../format';

interface Props {
  value: string;
  onChange: (planId: string) => void;
}

/** Card-style radio buttons, one per host Plan (the VM's size). */
export function HostPlanPicker({ value, onChange }: Props) {
  const plans = useHostPlans();

  if (!plans.data) return <Skeleton h={88} />;

  return (
    <Radio.Group value={value} onChange={onChange} label="Paket" description="Velikost vašega strežnika" withAsterisk>
      <SimpleGrid cols={{ base: 1, sm: 3 }} mt="xs">
        {plans.data.map((p) => (
          <Radio.Card key={p.id} value={p.id} p="md" radius="md">
            <Group wrap="nowrap" align="flex-start">
              <Radio.Indicator />
              <div>
                <Text fw={600}>{p.name}</Text>
                <Text size="sm" c="dimmed">
                  {p.cores} vCPU · {p.memoryMb / 1024} GB RAM
                </Text>
                <Text size="sm" c="dimmed">
                  {p.diskGb} GB diska
                </Text>
                <Text size="sm" fw={500} mt={4}>
                  {formatPrice(p.priceEurCents)} / mesec
                </Text>
              </div>
            </Group>
          </Radio.Card>
        ))}
      </SimpleGrid>
    </Radio.Group>
  );
}
