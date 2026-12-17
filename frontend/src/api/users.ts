import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { meKey, type User } from './auth';
import { apiFetch } from './client';

export interface Usage {
  projects: number;
  deployments: number;
  /** Running Deployments. */
  running: number;
  hosts: number;
  runningHosts: number;
  /** Sum of the Plan prices of running Deployments and running Docker hosts. Display only. */
  monthlyCostEurCents: number;
}

export interface Profile extends User {
  usage: Usage;
}

export function useProfile() {
  return useQuery({
    queryKey: ['profile'],
    queryFn: () => apiFetch<Profile>('/users/me'),
  });
}

/** Deletes the logged-in User and everything they own. */
export function useDeleteMe() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (password: string) =>
      apiFetch<void>('/users/me', { method: 'DELETE', body: JSON.stringify({ password }) }),
    onSuccess: () => {
      qc.clear();
      qc.setQueryData(meKey, null);
    },
  });
}
