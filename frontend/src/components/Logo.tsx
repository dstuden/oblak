import { Anchor, Title } from '@mantine/core';
import { Link } from 'react-router';

export function Logo({ to }: { to: string }) {
  return (
    <Anchor component={Link} to={to} underline="never" c="inherit">
      <Title order={3}>☁️ Oblak</Title>
    </Anchor>
  );
}
