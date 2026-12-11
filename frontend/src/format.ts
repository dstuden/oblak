// Formatting helpers: all user-facing dates and money use Slovenian conventions.

export function formatDate(iso: string): string {
  return new Date(iso).toLocaleDateString('sl-SI', { day: 'numeric', month: 'long', year: 'numeric' });
}
