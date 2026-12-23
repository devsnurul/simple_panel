"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Button, DataTable, Dialog, ErrorNote, PageHeader, Panel, TaskStatus } from "@/components/ui";
import { api, formatTime, isActive, refreshWhileActive, useAccount, useList, type Task, type TaskDetail } from "@/lib/api";

export default function TasksPage() {
  const client = useQueryClient();
  const tasks = useList<Task>("/tasks", refreshWhileActive);
  const canManage = useAccount().data?.permissions.includes("tasks.manage");
  const [openId, setOpenId] = useState<number>();
  const cleanup = useMutation({
    mutationFn: () => api.send<Task>("POST", "/maintenance/cleanup"),
    onSuccess: () => client.invalidateQueries({ queryKey: ["list", "/tasks"] }),
  });

  return (
    <>
      <PageHeader
        title="Tasks"
        description="Work the panel does in the background."
        action={canManage && <Button disabled={cleanup.isPending} onClick={() => cleanup.mutate()}>Clean up expired data</Button>}
      />
      <div className="space-y-4">
        <ErrorNote error={cleanup.error} />
        <Panel>
          <DataTable
            list={tasks}
            empty="No tasks have run yet."
            columns={[
              { header: "Task", cell: (t) => t.kind },
              { header: "Status", cell: (t) => <TaskStatus task={t} /> },
              { header: "Attempts", cell: (t) => `${t.attempts} of ${t.max_attempts}` },
              { header: "Created", cell: (t) => formatTime(t.created_at) },
              { header: "Details", cell: (t) => <Button aria-label={`View task ${t.id}`} onClick={() => setOpenId(t.id)}>View</Button> },
            ]}
          />
        </Panel>
      </div>
      {openId !== undefined && <TaskDialog id={openId} canManage={canManage} onClose={() => setOpenId(undefined)} />}
    </>
  );
}

function TaskDialog({ id, canManage, onClose }: { id: number; canManage?: boolean; onClose: () => void }) {
  const client = useQueryClient();
  const { data: task, error } = useQuery({
    queryKey: ["task", id],
    queryFn: () => api.get<TaskDetail>(`/tasks/${id}`),
    refetchInterval: (q) => (q.state.data && isActive(q.state.data) ? 2000 : false),
  });
  const cancel = useMutation({
    mutationFn: () => api.send("POST", `/tasks/${id}/cancel`),
    onSettled: () => Promise.all([
      client.invalidateQueries({ queryKey: ["task", id] }),
      client.invalidateQueries({ queryKey: ["list", "/tasks"] }),
    ]),
  });
  return (
    <Dialog title={`Task ${id}`} onClose={onClose}>
      <div className="space-y-4 text-sm">
        <ErrorNote error={error ?? cancel.error} />
        {task && (
          <>
            <p className="flex justify-between gap-4"><span>{task.kind}</span><TaskStatus task={task} /></p>
            {task.error && <p className="text-bad">{task.error}</p>}
            <pre className="max-h-72 overflow-auto rounded-md border border-line bg-canvas p-3 text-xs whitespace-pre-wrap">
              {task.logs.map((l) => l.message).join("\n") || "No output yet."}
            </pre>
          </>
        )}
        <div className="flex justify-end gap-2">
          {canManage && task && isActive(task) && (
            <Button variant="danger" disabled={cancel.isPending || task.cancel_requested} onClick={() => cancel.mutate()}>Cancel task</Button>
          )}
          <Button onClick={onClose}>Close</Button>
        </div>
      </div>
    </Dialog>
  );
}
