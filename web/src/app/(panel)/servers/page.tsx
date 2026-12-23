"use client";

import { useMutation, useQueryClient } from "@tanstack/react-query";
import Link from "next/link";
import { useState } from "react";
import { EnrollmentSteps } from "@/components/enrollment";
import { Button, DataTable, Dialog, ErrorNote, fieldErrors, Input, PageHeader, Panel, ServerStatus } from "@/components/ui";
import { api, heartbeat, percent, useAccount, useList, type Enrollment, type Server } from "@/lib/api";

export default function ServersPage() {
  const servers = useList<Server>("/servers", () => heartbeat);
  const canManage = useAccount().data?.permissions.includes("servers.manage");
  const [adding, setAdding] = useState(false);
  return (
    <>
      <PageHeader
        title="Servers"
        description="Every server connected to this panel."
        action={canManage && <Button variant="primary" onClick={() => setAdding(true)}>Add server</Button>}
      />
      <Panel>
        <DataTable
          list={servers}
          empty={canManage ? "No servers yet. Add your first one to see its health here." : "No servers yet."}
          columns={[
            { header: "Name", cell: (s) => <Link href={`/servers/detail?id=${s.id}`} className="font-medium text-accent underline">{s.name}</Link> },
            { header: "Status", cell: (s) => <ServerStatus server={s} /> },
            { header: "CPU", cell: (s) => reading(s, (m) => m.cpu_percent) },
            { header: "Memory", cell: (s) => reading(s, (m) => percent(m.memory_used, m.memory_total)) },
            { header: "Disk", cell: (s) => reading(s, (m) => percent(m.disk_used, m.disk_total)) },
            { header: "System", cell: (s) => s.system?.os ?? <span className="text-muted">Unknown</span> },
          ]}
        />
      </Panel>
      {adding && <AddServer onClose={() => setAdding(false)} />}
    </>
  );
}

/** Old readings of an offline server would look current, so they are left out. */
function reading(server: Server, pick: (m: NonNullable<Server["metrics"]>) => number) {
  const live = server.status === "healthy" || server.status === "warning";
  return live && server.metrics ? `${pick(server.metrics).toFixed(0)}%` : <span className="text-muted">–</span>;
}

function AddServer({ onClose }: { onClose: () => void }) {
  const client = useQueryClient();
  const create = useMutation({
    mutationFn: (name: FormDataEntryValue | null) => api.send<Enrollment>("POST", "/servers", { name }),
    onSuccess: () => client.invalidateQueries({ queryKey: ["list", "/servers"] }),
  });
  const close = () => { void client.invalidateQueries({ queryKey: ["list", "/servers"] }); onClose(); };
  if (create.data) {
    return <Dialog title={`Connect ${create.data.server.name}`} onClose={close}><EnrollmentSteps enrollment={create.data} onClose={close} /></Dialog>;
  }
  return (
    <Dialog title="Add server" onClose={onClose}>
      <form className="space-y-3" onSubmit={(e) => { e.preventDefault(); create.mutate(new FormData(e.currentTarget).get("name")); }}>
        <Input label="Name" name="name" required maxLength={100} autoComplete="off" hint="Anything that helps you recognize it, such as web-1." error={fieldErrors(create.error).name} />
        <ErrorNote error={create.error} />
        <div className="flex justify-end gap-2">
          <Button onClick={onClose}>Cancel</Button>
          <Button type="submit" variant="primary" disabled={create.isPending}>Continue</Button>
        </div>
      </form>
    </Dialog>
  );
}
