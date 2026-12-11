import { useQuery } from '@tanstack/react-query';
import { apiFetch } from './client';

export interface Health {
  status: string;
  runtime: 'docker' | 'fake';
}

export function useHealth() {
  return useQuery({
    queryKey: ['health'],
    queryFn: () => apiFetch<Health>('/health'),
  });
}
