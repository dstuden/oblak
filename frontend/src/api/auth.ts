import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { ApiError, apiFetch } from './client';

export interface User {
  id: number;
  email: string;
  isAdmin: boolean;
  createdAt: string;
}

export interface Credentials {
  email: string;
  password: string;
}

export const meKey = ['me'] as const;

/** The logged-in User, or null when nobody is logged in. */
export function useMe() {
  return useQuery({
    queryKey: meKey,
    queryFn: async () => {
      try {
        return await apiFetch<User>('/auth/me');
      } catch (err) {
        if (err instanceof ApiError && err.status === 401) return null;
        throw err;
      }
    },
    staleTime: Infinity,
  });
}

export function useLogin() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (c: Credentials) => apiFetch<User>('/auth/login', { method: 'POST', body: JSON.stringify(c) }),
    onSuccess: (user) => qc.setQueryData(meKey, user),
  });
}

export function useRegister() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (c: Credentials) => apiFetch<User>('/auth/register', { method: 'POST', body: JSON.stringify(c) }),
    onSuccess: (user) => qc.setQueryData(meKey, user),
  });
}

export function useLogout() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => apiFetch<void>('/auth/logout', { method: 'POST' }),
    onSuccess: () => {
      // Drop every cached query so the next User never sees this one's data.
      qc.clear();
      qc.setQueryData(meKey, null);
    },
  });
}
