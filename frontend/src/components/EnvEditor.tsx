import { Button, CloseButton, Group, Stack, Text, TextInput } from '@mantine/core';
import { monoInput } from '../styles';

export interface EnvRow {
  key: string;
  value: string;
}

export const ENV_KEY_PATTERN = /^[A-Za-z_][A-Za-z0-9_]*$/;

interface Props {
  rows: EnvRow[];
  onChange: (rows: EnvRow[]) => void;
}

/** Editable list of environment variables (name = value rows). */
export function EnvEditor({ rows, onChange }: Props) {
  function update(i: number, patch: Partial<EnvRow>) {
    onChange(rows.map((r, j) => (j === i ? { ...r, ...patch } : r)));
  }

  return (
    <Stack gap="xs">
      <Text size="sm" fw={500}>
        Okoljske spremenljivke
      </Text>
      {rows.map((row, i) => {
        const badKey = row.key !== '' && !ENV_KEY_PATTERN.test(row.key);
        return (
          <Group key={i} align="flex-start" wrap="nowrap">
            <TextInput
              placeholder="IME"
              styles={monoInput}
              value={row.key}
              error={badKey ? 'Samo črke, številke in _' : undefined}
              onChange={(e) => update(i, { key: e.currentTarget.value })}
              style={{ flex: 1 }}
            />
            <TextInput
              placeholder="vrednost"
              styles={monoInput}
              value={row.value}
              onChange={(e) => update(i, { value: e.currentTarget.value })}
              style={{ flex: 2 }}
            />
            <CloseButton mt={4} aria-label="Odstrani" onClick={() => onChange(rows.filter((_, j) => j !== i))} />
          </Group>
        );
      })}
      <div>
        <Button variant="subtle" size="xs" onClick={() => onChange([...rows, { key: '', value: '' }])}>
          + Dodaj spremenljivko
        </Button>
      </div>
    </Stack>
  );
}
