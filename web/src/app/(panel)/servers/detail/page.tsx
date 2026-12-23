"use client";

import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { Suspense, useState } from "react";
import { EnrollmentSteps } from "@/components/enrollment";
import { MetricChart } from "@/components/metric-chart";
import { Button, DataTable, Dialog, ErrorNote, Input, PageHeader, Panel, ServerStatus, Status, TaskStatus } from "@/components/ui";
import {
  api, formatBytes, formatDuration, formatTime, heartbeat, percent, refreshWhileActive, useAccount, useList,
  type Enrollment, type MetricPoint, type Server, type SystemService, type Task,
} from "@/lib/api";

export default function ServerPage() {
  return <Suspense><ServerDetail /></Suspense>;
}

function ServerDetail() {
  const id = Number(useSearchParams().get("id"));
  const canManage = useAccount().data?.permissions.includes("servers.manage");
  const { data: server, error } = useQuery({
    queryKey: ["server", id],
    queryFn: () => api.get<Server>(`/servers/${id}`),
    refetchInterval: heartbeat,
  });
  if (!server) return error ? <ErrorNote error={error} /> : <p role="status" className="text-sm text-muted">Loading…</p>;

  const live = server.status === "healthy" || server.status === "warning";
  const m = server.metrics;
  return (
    <>
      <p className="mb-2 text-sm"><Link href="/servers" className="text-accent underline">All servers</Link></p>
      <PageHeader
        title={server.name}
        description={server.system ? `${server.system.os}, ${server.system.arch}, ${server.system.cpus} CPU${server.system.cpus === 1 ? "" : "s"}` : "This server has not connected yet."}
        action={<div className="flex min-h-9 items-center text-sm"><ServerStatus server={server} /></div>}
      />
      <div className="space-y-6">
        {!live && server.last_seen_at && <p className="text-sm text-muted">Last seen {formatTime(server.last_seen_at)}. The readings below are from then.</p>}
        {m && (
          <dl className="grid grid-cols-2 gap-px overflow-hidden rounded-lg border border-line bg-line lg:grid-cols-5">
            <Reading label="CPU" value={`${m.cpu_percent.toFixed(0)}%`} note={`Load ${m.load1.toFixed(2)}`} />
            <Reading label="Memory" value={`${percent(m.memory_used, m.memory_total).toFixed(0)}%`} note={`${formatBytes(m.memory_used)} of ${formatBytes(m.memory_total)}`} />
            <Reading label="Disk" value={`${percent(m.disk_used, m.disk_total).toFixed(0)}%`} note={`${formatBytes(m.disk_used)} of ${formatBytes(m.disk_total)}`} />
            <Reading label="Network" value={`${formatBytes(m.network_rx)}/s`} note={`received, ${formatBytes(m.network_tx)}/s sent`} />
            <Reading label="Uptime" value={formatDuration(m.uptime_seconds)} note={server.system?.kernel ? `Kernel ${server.system.kernel}` : ""} />
          </dl>
        )}
        {m && <History id={id} />}
        {live && server.capabilities.includes("system.services.list") && <Services id={id} />}
        <Panel title="Task history"><ServerTasks id={id} /></Panel>
        {canManage && <Manage server={server} live={live} />}
      </div>
    </>
  );
}

function Reading({ label, value, note }: { label: string; value: string; note: string }) {
  return (
    <div className="bg-surface p-4 last:max-lg:col-span-2">
      <dt className="text-sm text-muted">{label}</dt>
      <dd className="mt-1 text-xl font-semibold">{value}</dd>
      <dd className="mt-0.5 text-xs break-words text-muted">{note}</dd>
    </div>
  );
}

const hour = 3_600_000;
const periods = { "1h": ["Last hour", hour], "24h": ["Last 24 hours", 24 * hour], "7d": ["Last 7 days", 168 * hour] } as const;
type Period = keyof typeof periods;

function History({ id }: { id: number }) {
  const [period, setPeriod] = useState<Period>("1h");
  const { data, error, isPlaceholderData } = useQuery({
    queryKey: ["metrics", id, period],
    // The time range belongs to the answer, so that axis and data always agree.
    queryFn: async () => ({ points: await api.get<MetricPoint[]>(`/servers/${id}/metrics?period=${period}`), to: Date.now(), length: periods[period][1] }),
    refetchInterval: 60_000,
    placeholderData: keepPreviousData,
  });
  const series = (key: "cpu" | "memory" | "disk") => data?.points.map((p) => ({ time: Date.parse(p.time), value: p[key] })) ?? [];
  return (
    <section>
      <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-sm font-semibold">History</h2>
        <select aria-label="Period" value={period} onChange={(e) => setPeriod(e.target.value as Period)} className="min-h-9 rounded-md border border-line bg-surface px-2 text-sm">
          {Object.entries(periods).map(([key, [label]]) => <option key={key} value={key}>{label}</option>)}
        </select>
      </div>
      <ErrorNote error={error} />
      {data && (
        <div className={isPlaceholderData ? "opacity-60" : ""}>
          <div className="grid gap-4 lg:grid-cols-3">
            {([["CPU use", "cpu"], ["Memory use", "memory"], ["Disk use", "disk"]] as const).map(([title, key]) => (
              <Panel key={key}><MetricChart title={title} samples={series(key)} from={data.to - data.length} to={data.to} gap={Math.max(data.length / 120, 60_000) * 2.5} /></Panel>
            ))}
          </div>
          <details className="mt-3 text-sm">
            <summary className="cursor-pointer text-muted">Show as table</summary>
            <div className="mt-2 max-h-72 overflow-auto rounded-lg border border-line bg-surface">
              <table className="w-full text-left">
                <thead className="text-muted"><tr>{["Time", "CPU", "Memory", "Disk"].map((h) => <th key={h} scope="col" className="px-4 py-2 font-medium">{h}</th>)}</tr></thead>
                <tbody>
                  {data.points.toReversed().map((p) => (
                    <tr key={p.time} className="border-t border-line">
                      <td className="px-4 py-1.5 whitespace-nowrap">{formatTime(p.time)}</td>
                      {[p.cpu, p.memory, p.disk].map((v, i) => <td key={i} className="px-4 py-1.5 tabular-nums">{v.toFixed(1)}%</td>)}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </details>
        </div>
      )}
    </section>
  );
}

const serviceColor: Record<string, string> = { active: "text-good", failed: "text-bad", activating: "text-warn" };

function Services({ id }: { id: number }) {
  const [all, setAll] = useState(false);
  const { data, error, refetch } = useQuery({
    queryKey: ["services", id],
    queryFn: () => api.get<SystemService[]>(`/servers/${id}/services`),
    staleTime: 30_000,
  });
  const failed = data?.filter((s) => s.active === "failed") ?? [];
  // Failures first, then running services; finished one-off services only on request.
  const shown = data && [...failed, ...data.filter((s) => s.active !== "failed" && (all || s.active !== "inactive"))].map((s, i) => ({ ...s, id: i }));
  return (
    <Panel title={data ? `Services, ${failed.length} failed` : "Services"}>
      <div className="max-h-96 overflow-y-auto">
        <DataTable
          list={{ items: shown, error, refetch, hasNextPage: false, isFetchingNextPage: false, fetchNextPage: () => undefined }}
          empty="No active services."
          columns={[
            { header: "Service", cell: (s) => <><p className="font-medium">{s.name}</p><p className="text-muted">{s.description}</p></> },
            { header: "State", cell: (s) => <Status color={serviceColor[s.active] ?? "text-muted"}>{s.active === s.sub ? s.active : `${s.active}, ${s.sub}`}</Status> },
          ]}
        />
      </div>
      {data && (
        <label className="flex items-center gap-2 border-t border-line px-4 py-3 text-sm">
          <input type="checkbox" className="size-4 accent-accent" checked={all} onChange={(e) => setAll(e.target.checked)} /> Show inactive services
        </label>
      )}
    </Panel>
  );
}

function ServerTasks({ id }: { id: number }) {
  const tasks = useList<Task>(`/tasks?server_id=${id}`, refreshWhileActive);
  return (
    <DataTable
      list={tasks}
      empty="No tasks have run on this server yet."
      columns={[
        { header: "Task", cell: (t) => t.kind },
        { header: "Status", cell: (t) => <><TaskStatus task={t} />{t.error && <p className="text-muted">{t.error}</p>}</> },
        { header: "Created", cell: (t) => formatTime(t.created_at) },
      ]}
    />
  );
}

function Manage({ server, live }: { server: Server; live: boolean }) {
  const client = useQueryClient();
  const router = useRouter();
  const [removing, setRemoving] = useState(false);
  const rotate = useMutation({
    mutationFn: () => api.send<Task>("POST", `/servers/${server.id}/rotate-credentials`),
    onSuccess: () => client.invalidateQueries({ queryKey: ["list", `/tasks?server_id=${server.id}`] }),
  });
  const reissue = useMutation({ mutationFn: () => api.send<Enrollment>("POST", `/servers/${server.id}/enrollment`) });
  const remove = useMutation({
    mutationFn: (name: FormDataEntryValue | null) => api.send("DELETE", `/servers/${server.id}?confirm=${encodeURIComponent(String(name))}`),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: ["list", "/servers"] });
      router.replace("/servers");
    },
  });
  const isNew = server.status === "pending";
  return (
    <Panel title="Manage">
      <div className="space-y-3 p-4">
        <ErrorNote error={rotate.error ?? reissue.error} />
        <div className="flex flex-wrap gap-2">
          {live && <Button disabled={rotate.isPending} onClick={() => rotate.mutate()}>Rotate agent key</Button>}
          <Button disabled={reissue.isPending} onClick={() => reissue.mutate()}>{isNew ? "New enrollment token" : "Replace agent"}</Button>
          <Button variant="danger" onClick={() => setRemoving(true)}>Remove server</Button>
        </div>
        {server.agent_version && <p className="text-sm text-muted">Agent version {server.agent_version}</p>}
      </div>
      {reissue.data && (
        <Dialog title={isNew ? `Connect ${server.name}` : `Replace the agent on ${server.name}`} onClose={reissue.reset}>
          <EnrollmentSteps enrollment={reissue.data} onClose={reissue.reset} />
        </Dialog>
      )}
      {removing && (
        <Dialog title={`Remove ${server.name}?`} onClose={() => setRemoving(false)}>
          <form className="space-y-3 text-sm" onSubmit={(e) => { e.preventDefault(); remove.mutate(new FormData(e.currentTarget).get("name")); }}>
            <p>The panel disconnects the agent and deletes the server&apos;s metric history. Nothing on the server itself is changed.</p>
            <Input label={`Type ${server.name} to confirm`} name="name" required autoComplete="off" />
            <ErrorNote error={remove.error} />
            <div className="flex justify-end gap-2">
              <Button onClick={() => setRemoving(false)}>Cancel</Button>
              <Button type="submit" variant="danger" disabled={remove.isPending}>Remove server</Button>
            </div>
          </form>
        </Dialog>
      )}
    </Panel>
  );
}
