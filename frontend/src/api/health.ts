import { useQuery } from '@tanstack/react-query';
import { apiFetch } from './client';

export interface Health {
  status: string;
  runtime: 'docker' | 'fake';
  /** The Proxmox client that creates Docker hosts; only 'fake' exists so far. */
  proxmox: 'fake' | 'pve';
}

export function useHealth() {
  return useQuery({
    queryKey: ['health'],
    queryFn: () => apiFetch<Health>('/health'),
  });
}
