import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { apiFetch } from './client';

export interface Project {
  id: number;
  name: string;
  createdAt: string;
}

const projectsKey = ['projects'] as const;
const projectKey = (id: number) => ['projects', id] as const;

export function useProjects() {
  return useQuery({
    queryKey: projectsKey,
    queryFn: () => apiFetch<Project[]>('/projects'),
  });
}

export function useProject(id: number) {
  return useQuery({
    queryKey: projectKey(id),
    queryFn: () => apiFetch<Project>(`/projects/${id}`),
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
