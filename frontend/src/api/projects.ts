import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { apiFetch } from './client';
import type { Deployment } from './deployments';
import { POLL_MS, projectKey, projectsKey } from './keys';

export interface Project {
  id: number;
  name: string;
  createdAt: string;
}

export interface ProjectDetail extends Project {
  deployments: Deployment[];
}

export function useProjects() {
  return useQuery({
    queryKey: projectsKey,
    queryFn: () => apiFetch<Project[]>('/projects'),
  });
}

/** The Project with its Deployments, polled so Status changes show up. */
export function useProject(id: number) {
  return useQuery({
    queryKey: projectKey(id),
    queryFn: () => apiFetch<ProjectDetail>(`/projects/${id}`),
    refetchInterval: POLL_MS,
  });
}

export function useCreateProject() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (name: string) => apiFetch<Project>('/projects', { method: 'POST', body: JSON.stringify({ name }) }),
    onSuccess: () => qc.invalidateQueries({ queryKey: projectsKey }),
  });
}

export function useDeleteProject() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: number) => apiFetch<void>(`/projects/${id}`, { method: 'DELETE' }),
    onSuccess: (_, id) => {
      qc.removeQueries({ queryKey: projectKey(id) });
      return qc.invalidateQueries({ queryKey: projectsKey, exact: true });
    },
  });
}
