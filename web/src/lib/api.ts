import { useInfiniteQuery, useQuery } from "@tanstack/react-query";

export const roles = ["owner", "admin", "developer", "operator", "viewer"] as const;
export type Role = (typeof roles)[number];
export type Permission = "users.read" | "users.manage" | "audit.read" | "tasks.read" | "tasks.manage" | "servers.read" | "servers.manage" | "ai.connect" | "ai.manage";

export type User = {
  id: number;
  email: string;
  name: string;
  role: Role;
  active: boolean;
  created_at: string;
  two_factor: boolean;
};
export type Account = User & { permissions: Permission[] };

export type TwoFactorSetup = { secret: string; uri: string };
export type Session = { id: number; created_at: string; last_seen_at: string; ip: string | null; user_agent: string; current: boolean };

export type Task = {
  id: number;
  kind: string;
  status: "queued" | "running" | "succeeded" | "failed" | "canceled";
  progress: number;
  error: string;
  attempts: number;
  max_attempts: number;
  cancel_requested: boolean;
  created_by: number | null;
  server_id: number | null;
  created_at: string;
  finished_at: string | null;
};
export type TaskDetail = Task & { logs: { id: number; created_at: string; message: string }[] };

export type Server = {
  id: number;
  name: string;
  status: "pending" | "offline" | "warning" | "healthy";
  system: { hostname: string; os: string; kernel: string; arch: string; cpus: number } | null;
  agent_version: string;
  capabilities: string[];
  metrics: {
    cpu_percent: number;
    load1: number;
    memory_total: number;
    memory_used: number;
    disk_total: number;
    disk_used: number;
    network_rx: number;
    network_tx: number;
    uptime_seconds: number;
  } | null;
  last_seen_at: string | null;
  created_at: string;
};
export type Enrollment = { server: Server; token: string; expires_at: string; installer_url: string };
export type MetricPoint = { time: string; cpu: number; memory: number; disk: number };
export type SystemService = { name: string; description: string; active: string; sub: string };

export type AuditEntry = {
  id: number;
  created_at: string;
  actor_email: string | null;
  action: string;
  target_type: string;
  target_id: number | null;
  ip: string | null;
  details: Record<string, unknown>;
};

export type AITool = { name: string; title: string; description: string };
export type AIOverview = { configured: boolean; enabled: boolean; endpoint: string; tools: (AITool & { enabled: boolean })[] };
export type AIConsent = { client_name: string; verified_host: string; redirect_host: string; local: boolean; tools: AITool[] };
export type AIClient = {
  id: number;
  client_name: string;
  client_id: string;
  user_email: string;
  server_ids: number[] | null;
  created_at: string;
  last_used_at: string | null;
  tools: string[];
};
export type AIActivity = {
  id: number;
  created_at: string;
  user_email: string;
  client_name: string;
  tool: string;
  server_id: number | null;
  status: "succeeded" | "failed" | "denied";
  input: Record<string, unknown>;
  result: string;
  error: string;
};

export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
    readonly fields: Record<string, string> = {},
  ) {
    super(message);
  }
}

type Page<T> = { data: T[]; next_cursor?: string };

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  let response: Response;
  try {
    response = await fetch(`/api/v1${path}`, {
      method,
      headers: body === undefined ? undefined : { "Content-Type": "application/json" },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
  } catch {
    throw new ApiError(0, "network", "Cannot reach Simple Panel. Check your connection and try again.");
  }
  if (response.status === 204) return undefined as T;
  // A proxy in front of the panel may answer with something other than JSON.
  const json = await response.json().catch(() => null);
  if (!response.ok || json === null) {
    const e = json?.error;
    throw new ApiError(response.status, e?.code ?? "unexpected", e?.message ?? `Unexpected response (${response.status}).`, e?.fields);
  }
  return json as T;
}

export const api = {
  get: async <T>(path: string) => (await request<{ data: T }>("GET", path)).data,
  send: async <T = void>(method: "POST" | "PATCH" | "DELETE", path: string, body?: unknown) =>
    (await request<{ data: T } | undefined>(method, path, body))?.data as T,
};

export const isUnauthenticated = (error: unknown) => error instanceof ApiError && error.status === 401;

export function useAccount() {
  return useQuery({ queryKey: ["me"], queryFn: () => api.get<Account>("/auth/me") });
}

/** Loads a cursor-paginated list. refresh decides how often to reload while the page is open. */
export function useList<T>(path: string, refresh?: (items: T[]) => number | false) {
  const query = useInfiniteQuery({
    queryKey: ["list", path],
    queryFn: ({ pageParam }) => request<Page<T>>("GET", path + (pageParam && `${path.includes("?") ? "&" : "?"}cursor=${pageParam}`)),
    initialPageParam: "",
    getNextPageParam: (last) => last.next_cursor,
    refetchInterval: (q) => refresh?.(q.state.data?.pages.flatMap((p) => p.data) ?? []) ?? false,
  });
  return { ...query, items: query.data?.pages.flatMap((p) => p.data) };
}

export const isActive = (task: Task) => task.status === "queued" || task.status === "running";
export const refreshWhileActive = (tasks: Task[]) => (tasks.some(isActive) ? 2000 : false);

/** How often agents report, and so how often it is worth asking. */
export const heartbeat = 15_000;

export const percent = (used: number, total: number) => (100 * used) / total;

export function formatBytes(bytes: number) {
  const units = ["B", "KB", "MB", "GB", "TB", "PB"];
  const power = bytes < 1 ? 0 : Math.min(Math.floor(Math.log2(bytes) / 10), units.length - 1);
  const value = bytes / 1024 ** power;
  return `${value.toFixed(value < 10 && power > 0 ? 1 : 0)} ${units[power]}`;
}

export function formatDuration(seconds: number) {
  const days = Math.floor(seconds / 86400);
  const hours = Math.floor(seconds / 3600) % 24;
  return days > 0 ? `${days}d ${hours}h` : hours > 0 ? `${hours}h ${Math.floor(seconds / 60) % 60}m` : `${Math.floor(seconds / 60)}m`;
}

export const formatTime = (iso: string) =>
  new Date(iso).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });
