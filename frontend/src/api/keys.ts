// Shared TanStack Query keys and polling interval, so api modules don't import each other.

/** How often the UI polls while something may change. */
export const POLL_MS = 3000;
export const POLL_PENDING_MS = 1000;

export const projectsKey = ['projects'] as const;
export const projectKey = (id: number) => ['projects', id] as const;
export const deploymentKey = (id: number) => ['deployments', id] as const;
export const deploymentLogsKey = (id: number) => ['deployments', id, 'logs'] as const;
export const hostsKey = ['hosts'] as const;
export const hostKey = (id: number) => ['hosts', id] as const;
export const hostDeploymentsKey = (id: number) => ['hosts', id, 'deployments'] as const;
