"use client";

import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Button, DataTable, Dialog, ErrorNote, fieldErrors, Input, PageHeader, Panel, Select, Status } from "@/components/ui";
import { api, formatTime, roles, useAccount, useList, type Role, type User } from "@/lib/api";

/** Mirrors the server's rule so the page offers only what will be accepted. */
const assignable = (role?: Role) => (role === "owner" ? roles : role === "admin" ? roles.slice(2) : []);

const roleOptions = (options: readonly Role[]) => options.map((r) => <option key={r} value={r}>{r[0]?.toUpperCase() + r.slice(1)}</option>);

export default function UsersPage() {
  const me = useAccount().data;
  const users = useList<User>("/users");
  const [dialog, setDialog] = useState<"new" | User>();
  const allowed = assignable(me?.role);
  const close = () => setDialog(undefined);

  return (
    <>
      <PageHeader
        title="Users & access"
        description="Who can sign in, and what they may do."
        action={allowed.length > 0 && <Button variant="primary" onClick={() => setDialog("new")}>Add user</Button>}
      />
      <Panel>
        <DataTable
          list={users}
          empty="No users yet."
          columns={[
            { header: "Name", cell: (u) => <><p className="font-medium">{u.name}</p><p className="text-muted">{u.email}</p></> },
            { header: "Role", cell: (u) => <span className="capitalize">{u.role}</span> },
            { header: "Status", cell: (u) => <Status color={u.active ? "text-good" : "text-muted"}>{u.active ? "active" : "deactivated"}</Status> },
            { header: "Two-factor", cell: (u) => (u.two_factor ? "On" : <span className="text-muted">Off</span>) },
            { header: "Added", cell: (u) => formatTime(u.created_at) },
            {
              header: "Actions",
              cell: (u) => u.id === me?.id ? <span className="text-muted">You</span>
                : allowed.includes(u.role) && <Button aria-label={`Edit ${u.name}`} onClick={() => setDialog(u)}>Edit</Button>,
            },
          ]}
        />
      </Panel>
      {dialog === "new" && <AddUser allowed={allowed} onClose={close} />}
      {dialog && dialog !== "new" && <EditUser user={dialog} allowed={allowed} onClose={close} />}
    </>
  );
}

function useSave(send: (form: FormData) => Promise<User>, onClose: () => void) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: send,
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: ["list", "/users"] });
      onClose();
    },
  });
}

function AddUser({ allowed, onClose }: { allowed: readonly Role[]; onClose: () => void }) {
  const save = useSave((form) => api.send<User>("POST", "/users", Object.fromEntries(form)), onClose);
  const errors = fieldErrors(save.error);
  return (
    <Dialog title="Add user" onClose={onClose}>
      <form className="space-y-3" onSubmit={(e) => { e.preventDefault(); save.mutate(new FormData(e.currentTarget)); }}>
        <Input label="Name" name="name" autoComplete="off" required maxLength={100} error={errors.name} />
        <Input label="Email" name="email" type="email" autoComplete="off" required error={errors.email} />
        <Select label="Role" name="role" defaultValue="viewer" error={errors.role}>{roleOptions(allowed)}</Select>
        <Input label="Initial password" name="password" type="password" autoComplete="new-password" required minLength={12} error={errors.password}
          hint="At least 12 characters. Share it privately and ask them to change it." />
        <ErrorNote error={save.error} />
        <div className="flex justify-end gap-2">
          <Button onClick={onClose}>Cancel</Button>
          <Button type="submit" variant="primary" disabled={save.isPending}>Add user</Button>
        </div>
      </form>
    </Dialog>
  );
}

function EditUser({ user, allowed, onClose }: { user: User; allowed: readonly Role[]; onClose: () => void }) {
  const [active, setActive] = useState(user.active);
  const save = useSave((form) => api.send<User>("PATCH", `/users/${user.id}`, { role: form.get("role"), active }), onClose);
  const reset = useSave(async () => { await api.send("DELETE", `/users/${user.id}/two-factor`); return user; }, onClose);
  const [resetting, setResetting] = useState(false);
  const deactivating = user.active && !active;
  return (
    <Dialog title={`Edit ${user.name}`} onClose={onClose}>
      <form className="space-y-3" onSubmit={(e) => { e.preventDefault(); save.mutate(new FormData(e.currentTarget)); }}>
        <Select label="Role" name="role" defaultValue={user.role} error={fieldErrors(save.error).role}>{roleOptions(allowed)}</Select>
        <label className="flex min-h-9 items-center gap-2 text-sm">
          <input type="checkbox" className="size-4 accent-accent" checked={active} onChange={(e) => setActive(e.target.checked)} />
          Can sign in
        </label>
        {deactivating && <p role="status" className="text-sm text-bad">{user.name} will be signed out everywhere immediately.</p>}
        {user.two_factor && (
          <div className="space-y-2 border-t border-line pt-3 text-sm">
            {resetting ? (
              <>
                <p>Turn off two-factor sign-in only if {user.name} lost their device and recovery codes, and you are sure who is asking.</p>
                <Button variant="danger" disabled={reset.isPending} onClick={() => reset.mutate(new FormData())}>Turn off two-factor sign-in</Button>
              </>
            ) : <Button onClick={() => setResetting(true)}>Lost their device?</Button>}
            <ErrorNote error={reset.error} />
          </div>
        )}
        <ErrorNote error={save.error} />
        <div className="flex justify-end gap-2">
          <Button onClick={onClose}>Cancel</Button>
          <Button type="submit" variant={deactivating ? "danger" : "primary"} disabled={save.isPending}>
            {deactivating ? "Deactivate user" : "Save changes"}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}
