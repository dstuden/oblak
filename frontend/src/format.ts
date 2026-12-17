// Formatting helpers: all user-facing dates and money use Slovenian conventions.
import type { Deployment, Plan } from './api/deployments';
import type { HostPlan } from './api/hosts';

export function formatDate(iso: string): string {
  return new Date(iso).toLocaleDateString('sl-SI', { day: 'numeric', month: 'long', year: 'numeric' });
}

const eur = new Intl.NumberFormat('sl-SI', { style: 'currency', currency: 'EUR' });

export function formatPrice(cents: number): string {
  return eur.format(cents / 100);
}

export function formatPlanSpecs(p: Plan): string {
  const cpu = p.cpus.toLocaleString('sl-SI');
  const mem = p.memoryMb >= 1024 ? `${p.memoryMb / 1024} GB` : `${p.memoryMb} MB`;
  return `${cpu} CPU · ${mem} RAM`;
}

export function formatHostPlanSpecs(p: HostPlan): string {
  const mem = p.memoryMb >= 1024 ? `${p.memoryMb / 1024} GB` : `${p.memoryMb} MB`;
  return `${p.cores} vCPU · ${mem} RAM · ${p.diskGb} GB diska`;
}

/**
 * The address a running Image Deployment is reachable at: on its Docker host's
 * IP (ADR-0008), or, for a local Deployment, on the machine serving Oblak.
 * Null while the host's IP isn't known yet.
 */
export function deploymentUrl(d: Deployment, hostIp?: string): string | null {
  if (d.hostPort === null) return null;
  if (d.hostId !== null) return hostIp ? `http://${hostIp}:${d.hostPort}` : null;
  return `${window.location.protocol}//${window.location.hostname}:${d.hostPort}`;
}

export function sourceLabel(d: Deployment): string {
  return d.source.type === 'image' ? d.source.image : 'Compose datoteka';
}
