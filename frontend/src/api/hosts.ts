import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { apiFetch, isApiError } from './client';
import type { Deployment } from './deployments';
import { POLL_MS, POLL_PENDING_MS, hostDeploymentsKey, hostKey, hostsKey } from './keys';

export type HostStatus = 'provisioning' | 'running' | 'stopped' | 'failed' | 'deleting';

/** A Docker host: one User's dedicated VM (ADR-0006). */
export interface Host {
  id: number;
  name: string;
  planId: string;
  status: HostStatus;
  error: string;
  /** Empty until the Docker host has run. */
  ip: string;
  createdAt: string;
}

export interface HostPlan {
  id: string;
  name: string;
  cores: number;
  memoryMb: number;
  diskGb: number;
  priceEurCents: number;
}

export type HostAction = 'start' | 'stop' | 'reboot';

/** True while a background job is changing the Docker host. */
export function isBusy(status: HostStatus): boolean {
  return status === 'provisioning' || status === 'deleting';
}

export function useHostPlans() {
  return useQuery({
    queryKey: ['host-plans'],
    queryFn: () => apiFetch<HostPlan[]>('/host-plans'),
    staleTime: Infinity,
  });
}

/** The User's Docker hosts, polled faster while one is being created or deleted. */
export function useHosts() {
  return useQuery({
    queryKey: hostsKey,
    queryFn: () => apiFetch<Host[]>('/hosts'),
    refetchInterval: (q) => (q.state.data?.some((h) => isBusy(h.status)) ? POLL_PENDING_MS : POLL_MS),
  });
}

export function useHost(id: number) {
  return useQuery({
    queryKey: hostKey(id),
    queryFn: () => apiFetch<Host>(`/hosts/${id}`),
    refetchInterval: (q) => {
      // A deleted Docker host answers 404: stop polling it.
      if (isApiError(q.state.error, 404)) return false;
      return q.state.data && isBusy(q.state.data.status) ? POLL_PENDING_MS : POLL_MS;
    },
    retry: (count, err) => !isApiError(err, 404) && count < 3,
  });
}

/** The Docker host of a Deployment, or nothing for a local Deployment (id null). */
export function useHostOf(id: number | null) {
  return useQuery({
    queryKey: hostKey(id ?? 0),
    queryFn: () => apiFetch<Host>(`/hosts/${id}`),
    enabled: id !== null,
    refetchInterval: (q) => (q.state.data && isBusy(q.state.data.status) ? POLL_PENDING_MS : POLL_MS),
  });
}

/** The Deployments that run on a Docker host. */
export function useHostDeployments(id: number) {
  return useQuery({
    queryKey: hostDeploymentsKey(id),
    queryFn: () => apiFetch<Deployment[]>(`/hosts/${id}/deployments`),
    refetchInterval: POLL_MS,
  });
}

/** Docker hosts a new Deployment can go on: running, or still being created. */
export function canTakeDeployments(h: Host): boolean {
  return h.status === 'running' || h.status === 'provisioning';
}

export function useCreateHost() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (input: { name: string; planId: string }) =>
      apiFetch<Host>('/hosts', { method: 'POST', body: JSON.stringify(input) }),
    onSuccess: (h) => {
      qc.setQueryData(hostKey(h.id), h);
      return qc.invalidateQueries({ queryKey: hostsKey, exact: true });
    },
  });
}

export function useHostAction(h: Host) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (action: HostAction) => apiFetch<Host>(`/hosts/${h.id}/${action}`, { method: 'POST' }),
    onSuccess: (updated) => {
      qc.setQueryData(hostKey(h.id), updated);
      return qc.invalidateQueries({ queryKey: hostsKey, exact: true });
    },
  });
}

/** Starts deleting the Docker host; it disappears once its VM is gone. */
export function useDeleteHost(h: Host) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => apiFetch<Host>(`/hosts/${h.id}`, { method: 'DELETE' }),
    onSuccess: (updated) => {
      qc.setQueryData(hostKey(h.id), updated);
      return qc.invalidateQueries({ queryKey: hostsKey, exact: true });
    },
  });
}
