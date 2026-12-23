"use client";

import Link from "next/link";
import { DataTable, PageHeader, Panel, TaskStatus } from "@/components/ui";
import { formatTime, refreshWhileActive, useList, type Task } from "@/lib/api";

export default function OverviewPage() {
  const tasks = useList<Task>("/tasks", refreshWhileActive);
  return (
    <>
      <PageHeader title="Overview" description="What is happening on this panel." />
      <div className="space-y-6">
        <Panel title="Servers">
          <p className="p-8 text-center text-sm text-muted">
            Server management is not available in this version. It arrives with the server agent.
          </p>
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
