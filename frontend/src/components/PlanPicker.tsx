import { Group, Radio, SimpleGrid, Skeleton, Text } from '@mantine/core';
import { usePlans } from '../api/deployments';
import { formatPlanSpecs, formatPrice } from '../format';

interface Props {
  value: string;
  onChange: (planId: string) => void;
}

/** Card-style radio buttons, one per Plan. */
export function PlanPicker({ value, onChange }: Props) {
  const plans = usePlans();

  if (!plans.data) return <Skeleton h={88} />;

  return (
    <Radio.Group value={value} onChange={onChange} label="Paket" withAsterisk>
      <SimpleGrid cols={{ base: 1, sm: 3 }} mt="xs">
        {plans.data.map((p) => (
          <Radio.Card key={p.id} value={p.id} p="md" radius="md">
            <Group wrap="nowrap" align="flex-start">
              <Radio.Indicator />
              <div>
                <Text fw={600}>{p.name}</Text>
                <Text size="sm" c="dimmed">
                  {formatPlanSpecs(p)}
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
