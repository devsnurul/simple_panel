"use client";

import Link from "next/link";
import { DataTable, PageHeader, Panel, ServerStatus, TaskStatus } from "@/components/ui";
import { formatTime, heartbeat, refreshWhileActive, useList, type Server, type Task } from "@/lib/api";

const urgency = { warning: 0, offline: 1, pending: 2, healthy: 3 };

export default function OverviewPage() {
  const servers = useList<Server>("/servers", () => heartbeat);
  const tasks = useList<Task>("/tasks", refreshWhileActive);
  const attention = servers.items?.filter((s) => s.status === "offline" || s.status === "warning").length;
  return (
    <>
      <PageHeader
        title="Overview"
        description={!servers.items?.length ? "What is happening on your servers."
          : attention ? `${attention} ${attention === 1 ? "server needs" : "servers need"} attention.` : "No server needs attention."}
      />
      <div className="space-y-6">
        <Panel title="Servers">
          <DataTable
            list={{ ...servers, items: servers.items?.toSorted((a, b) => urgency[a.status] - urgency[b.status]).slice(0, 5), hasNextPage: false }}
            empty="No servers yet."
            columns={[
              { header: "Name", cell: (s) => <Link href={`/servers/detail?id=${s.id}`} className="font-medium text-accent underline">{s.name}</Link> },
              { header: "Status", cell: (s) => <ServerStatus server={s} /> },
              { header: "Last seen", cell: (s) => (s.last_seen_at ? formatTime(s.last_seen_at) : "Never") },
            ]}
          />
          <p className="border-t border-line px-4 py-3 text-sm"><Link href="/servers" className="text-accent underline">{servers.items?.length === 0 ? "Add a server" : "View all servers"}</Link></p>
        </Panel>
        <Panel title="Recent tasks">
          <DataTable
            list={{ ...tasks, items: tasks.items?.slice(0, 5), hasNextPage: false }}
            empty="No tasks have run yet."
            columns={[
              { header: "Task", cell: (t) => t.kind },
              { header: "Status", cell: (t) => <TaskStatus task={t} /> },
              { header: "Created", cell: (t) => formatTime(t.created_at) },
            ]}
          />
          <p className="border-t border-line px-4 py-3 text-sm"><Link href="/tasks" className="text-accent underline">View all tasks</Link></p>
        </Panel>
      </div>
    </>
  );
}
