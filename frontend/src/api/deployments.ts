import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { apiFetch, apiFetchText } from './client';
import { POLL_MS, POLL_PENDING_MS, deploymentKey, deploymentLogsKey, hostsKey, projectKey } from './keys';

export type DeploymentStatus = 'pending' | 'running' | 'stopped' | 'failed';

export type Source =
  | { type: 'image'; image: string; containerPort: number; env?: Record<string, string> }
  | { type: 'compose'; composeYaml: string };

export interface Deployment {
  id: number;
  projectId: number;
  name: string;
  source: Source;
  /** null for Compose Deployments. */
  hostPort: number | null;
  /** The Docker host it runs on; null for a local Deployment (from before Docker hosts). */
  hostId: number | null;
  /** Local Deployments only; on a Docker host the host's Plan applies. */
  planId: string;
  status: DeploymentStatus;
  error: string;
  createdAt: string;
}

export interface Plan {
  id: string;
  name: string;
  cpus: number;
  memoryMb: number;
  priceEurCents: number;
}

/** Where a new Deployment runs: an existing Docker host, or a new one created with it. */
export type HostTarget = { hostId: number } | { newHost: { name: string; planId: string } };

export type CreateDeploymentInput = { name: string; source: Source } & HostTarget;

export type DeploymentAction = 'start' | 'stop' | 'restart';

export function usePlans() {
  return useQuery({
    queryKey: ['plans'],
    queryFn: () => apiFetch<Plan[]>('/plans'),
    staleTime: Infinity,
  });
}

export function useDeployment(id: number) {
  return useQuery({
    queryKey: deploymentKey(id),
    queryFn: () => apiFetch<Deployment>(`/deployments/${id}`),
    refetchInterval: (q) => (q.state.data?.status === 'pending' ? POLL_PENDING_MS : POLL_MS),
  });
}

export function useDeploymentLogs(id: number) {
  return useQuery({
    queryKey: deploymentLogsKey(id),
    queryFn: () => apiFetchText(`/deployments/${id}/logs?tail=200`),
    refetchInterval: POLL_MS,
  });
}

export function useCreateDeployment(projectId: number) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (input: CreateDeploymentInput) =>
      apiFetch<Deployment>(`/projects/${projectId}/deployments`, { method: 'POST', body: JSON.stringify(input) }),
    onSuccess: (d) => {
      qc.setQueryData(deploymentKey(d.id), d);
      return Promise.all([
        qc.invalidateQueries({ queryKey: projectKey(projectId) }),
        // A new Docker host may have been created, and the host's list changed.
        qc.invalidateQueries({ queryKey: hostsKey }),
      ]);
    },
  });
}

export function useDeploymentAction(d: Deployment) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (action: DeploymentAction) =>
      apiFetch<Deployment>(`/deployments/${d.id}/${action}`, { method: 'POST' }),
    onSuccess: (updated) => {
      qc.setQueryData(deploymentKey(d.id), updated);
      return Promise.all([
        qc.invalidateQueries({ queryKey: deploymentLogsKey(d.id) }),
        qc.invalidateQueries({ queryKey: projectKey(d.projectId) }),
      ]);
    },
  });
}

export function useDeleteDeployment(d: Deployment) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => apiFetch<void>(`/deployments/${d.id}`, { method: 'DELETE' }),
    onSuccess: () => {
      qc.removeQueries({ queryKey: deploymentKey(d.id) });
      return Promise.all([
        qc.invalidateQueries({ queryKey: projectKey(d.projectId) }),
        qc.invalidateQueries({ queryKey: hostsKey }),
      ]);
    },
  });
}
