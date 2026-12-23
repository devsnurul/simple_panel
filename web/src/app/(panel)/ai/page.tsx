"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useDeferredValue, useState } from "react";
import { Button, DataTable, Dialog, ErrorNote, Input, PageHeader, Panel, Select, Status } from "@/components/ui";
import { api, formatTime, useAccount, useList, type AIActivity, type AIClient, type AIOverview, type Server } from "@/lib/api";

const statusColor = { succeeded: "text-good", failed: "text-bad", denied: "text-warn" };

export default function AIPage() {
  const queries = useQueryClient();
  const manages = useAccount().data?.permissions.includes("ai.manage") ?? false;
  const overview = useQuery({ queryKey: ["ai"], queryFn: () => api.get<AIOverview>("/ai") });
  const clients = useList<AIClient>("/ai/clients");
  const servers = useList<Server>("/servers?limit=200");
  const [search, setSearch] = useState("");
  const [status, setStatus] = useState("");
  const activity = useList<AIActivity>(`/ai/activity?search=${encodeURIComponent(useDeferredValue(search))}&status=${status}`);
  const [leaving, setLeaving] = useState<AIClient>();

  const change = useMutation({
    mutationFn: ({ path, enabled }: { path: string; enabled: boolean }) => api.send("PATCH", path, { enabled }),
    onSuccess: () => Promise.all([queries.invalidateQueries({ queryKey: ["ai"] }), queries.invalidateQueries({ queryKey: ["list", "/ai/clients"] })]),
  });
  const disconnect = useMutation({
    mutationFn: (client: AIClient) => api.send("DELETE", `/ai/clients/${client.id}`),
    onSuccess: () => { setLeaving(undefined); return queries.invalidateQueries({ queryKey: ["list", "/ai/clients"] }); },
  });

  const ai = overview.data;
  const serverName = (id: number) => servers.items?.find((s) => s.id === id)?.name ?? `Server ${id}`;
  return (
    <>
      <PageHeader title="AI & MCP" description="Let AI assistants look at your servers for you. They can read, but not change anything." />
      <div className="space-y-6">
        <ErrorNote error={overview.error ?? change.error} />
        {ai && (
          <Panel title="Access">
            <div className="space-y-4 p-4 text-sm">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <Status color={ai.enabled ? "text-good" : "text-muted"}>{ai.enabled ? "on" : "off"}</Status>
                {manages && ai.configured && (
                  <Button variant={ai.enabled ? "secondary" : "primary"} disabled={change.isPending} onClick={() => change.mutate({ path: "/ai", enabled: !ai.enabled })}>
                    {ai.enabled ? "Turn off AI access" : "Turn on AI access"}
                  </Button>
                )}
              </div>
              {!ai.configured && <p>Before turning this on, set <code>SIMPLEPANEL_PUBLIC_URL</code> on the server to the address you use to open this panel, then restart it.</p>}
              {ai.configured && !ai.enabled && !manages && <p>An owner or administrator can turn it on.</p>}
              {ai.enabled && <Guide endpoint={ai.endpoint} />}
            </div>
          </Panel>
        )}

        <Panel title={manages ? "Connected AI clients" : "Your connected AI clients"}>
          <DataTable
            list={clients}
            empty="No AI client is connected."
            columns={[
              { header: "Name", cell: (c) => <><p className="font-medium">{c.client_name}</p><p className="text-xs break-all text-muted">{c.client_id}</p></> },
              { header: "Acts for", cell: (c) => c.user_email },
              { header: "Servers", cell: (c) => c.server_ids?.map(serverName).join(", ") ?? "All" },
              { header: "Allowed tools", cell: (c) => (
                <details>
                  <summary className="cursor-pointer whitespace-nowrap">{c.tools.length} read-only</summary>
                  <ul className="mt-1 text-xs text-muted">{c.tools.map((t) => <li key={t}>{t}</li>)}</ul>
                </details>
              ) },
              { header: "Last used", cell: (c) => <span className="whitespace-nowrap">{c.last_used_at ? formatTime(c.last_used_at) : "Never"}</span> },
              { header: "Actions", cell: (c) => <Button aria-label={`Disconnect ${c.client_name}`} onClick={() => { disconnect.reset(); setLeaving(c); }}>Disconnect</Button> },
            ]}
          />
        </Panel>

        {ai && (
          <Panel title="Tools">
            <ul className="divide-y divide-line">
              {ai.tools.map((t) => (
                <li key={t.name} className="flex items-center justify-between gap-4 px-4 py-3 text-sm">
                  <div className="min-w-0">
                    <p className="font-medium">{t.title} <span className="font-normal text-muted">· {t.name} · read-only</span></p>
                    <p className="text-muted">{t.description}</p>
                  </div>
                  {manages ? (
                    <Button aria-label={`${t.enabled ? "Block" : "Allow"} ${t.title}`} disabled={change.isPending} onClick={() => change.mutate({ path: `/ai/tools/${t.name}`, enabled: !t.enabled })}>
                      {t.enabled ? "Block" : "Allow"}
                    </Button>
                  ) : !t.enabled && <span className="text-muted">Blocked</span>}
                </li>
              ))}
            </ul>
          </Panel>
        )}

        <Panel title="Activity">
          <div className="grid gap-3 border-b border-line px-4 pt-3 sm:grid-cols-2">
            <Input label="Search" type="search" placeholder="Tool, client or user" value={search} onChange={(e) => setSearch(e.target.value)} />
            <Select label="Result" value={status} onChange={(e) => setStatus(e.target.value)}>
              <option value="">All</option>
              <option value="succeeded">Succeeded</option>
              <option value="failed">Failed</option>
              <option value="denied">Denied</option>
            </Select>
          </div>
          <DataTable
            list={activity}
            empty="Nothing found."
            columns={[
              { header: "Time", cell: (a) => <span className="whitespace-nowrap">{formatTime(a.created_at)}</span> },
              { header: "Client", cell: (a) => <><p>{a.client_name}</p><p className="text-xs text-muted">{a.user_email}</p></> },
              { header: "Tool", cell: (a) => a.tool },
              { header: "Server", cell: (a) => a.server_id && serverName(a.server_id) },
              { header: "Result", cell: (a) => <Status color={statusColor[a.status]}>{a.status}</Status> },
              { header: "Details", cell: (a) => (
                <div className="min-w-64 text-xs break-all text-muted">
                  <p>{a.error || a.result}</p>
                  {Object.keys(a.input).length > 0 && <code>{JSON.stringify(a.input)}</code>}
                </div>
              ) },
            ]}
          />
        </Panel>
      </div>

      {leaving && (
        <Dialog title={`Disconnect ${leaving.client_name}?`} onClose={() => setLeaving(undefined)}>
          <div className="space-y-4 text-sm">
            <p>It loses access at once. To use it again, {leaving.user_email} has to connect it again.</p>
            <ErrorNote error={disconnect.error} />
            <div className="flex justify-end gap-2">
              <Button onClick={() => setLeaving(undefined)}>Cancel</Button>
              <Button variant="danger" disabled={disconnect.isPending} onClick={() => disconnect.mutate(leaving)}>Disconnect</Button>
            </div>
          </div>
        </Dialog>
      )}
    </>
  );
}

function Guide({ endpoint }: { endpoint: string }) {
  const code = "mt-1 block overflow-x-auto rounded-md border border-line bg-canvas p-3 text-xs break-all select-all";
  return (
    <div className="space-y-3">
      <div>
        <p>Add this address to your AI application as a remote MCP server or custom connector:</p>
        <code className={code}>{endpoint}</code>
      </div>
      <div>
        <p>In Claude Code, run this and then use <code>/mcp</code> to sign in:</p>
        <code className={code}>claude mcp add --transport http simple-panel {endpoint}</code>
      </div>
      <p className="text-muted">The application then opens this panel, where you approve it. No password or key is needed. Assistants that run in the cloud can connect only if this panel is reachable from the internet.</p>
    </div>
  );
}
