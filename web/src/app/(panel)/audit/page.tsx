"use client";

import { DataTable, PageHeader, Panel } from "@/components/ui";
import { formatTime, useList, type AuditEntry } from "@/lib/api";

export default function AuditPage() {
  const entries = useList<AuditEntry>("/audit-logs");
  return (
    <>
      <PageHeader title="Audit log" description="Sign-ins and changes, newest first." />
      <Panel>
        <DataTable
          list={entries}
          empty="Nothing has been recorded yet."
          columns={[
            { header: "Time", cell: (e) => <span className="whitespace-nowrap">{formatTime(e.created_at)}</span> },
            { header: "Who", cell: (e) => e.actor_email ?? <span className="text-muted">Not signed in</span> },
            { header: "Action", cell: (e) => e.action },
            { header: "Target", cell: (e) => `${e.target_type} ${e.target_id ?? ""}` },
            { header: "Address", cell: (e) => e.ip ?? <span className="text-muted">Command line</span> },
            { header: "Details", cell: (e) => Object.keys(e.details).length > 0 && <code className="block min-w-64 text-xs break-all text-muted">{JSON.stringify(e.details)}</code> },
          ]}
        />
      </Panel>
    </>
  );
}
