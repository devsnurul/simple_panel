import { useInfiniteQuery, useQuery } from "@tanstack/react-query";

export const roles = ["owner", "admin", "developer", "operator", "viewer"] as const;
export type Role = (typeof roles)[number];
export type Permission = "users.read" | "users.manage" | "audit.read" | "tasks.read" | "tasks.manage";

export type User = {
  id: number;
  email: string;
  name: string;
  role: Role;
  active: boolean;
  created_at: string;
};
export type Account = User & { permissions: Permission[] };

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
  created_at: string;
  finished_at: string | null;
};
export type TaskDetail = Task & { logs: { id: number; created_at: string; message: string }[] };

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
  send: async <T = void>(method: "POST" | "PATCH", path: string, body?: unknown) =>
    (await request<{ data: T } | undefined>(method, path, body))?.data as T,
};

export const isUnauthenticated = (error: unknown) => error instanceof ApiError && error.status === 401;

export function useAccount() {
  return useQuery({ queryKey: ["me"], queryFn: () => api.get<Account>("/auth/me") });
}

/** Loads a cursor-paginated list. refresh decides how often to reload while the page is open. */
export function useList<T>(path: string, refresh?: (items: T[]) => number | false, enabled = true) {
  const query = useInfiniteQuery({
    queryKey: ["list", path],
    queryFn: ({ pageParam }) => request<Page<T>>("GET", path + (pageParam && `?cursor=${pageParam}`)),
    initialPageParam: "",
    getNextPageParam: (last) => last.next_cursor,
    refetchInterval: (q) => refresh?.(q.state.data?.pages.flatMap((p) => p.data) ?? []) ?? false,
    enabled,
  });
  return { ...query, items: query.data?.pages.flatMap((p) => p.data) };
}

export const isActive = (task: Task) => task.status === "queued" || task.status === "running";
export const refreshWhileActive = (tasks: Task[]) => (tasks.some(isActive) ? 2000 : false);

export const formatTime = (iso: string) =>
  new Date(iso).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });
