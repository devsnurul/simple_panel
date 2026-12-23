"use client";

import { useEffect, useId, useRef, type ComponentProps, type ReactNode } from "react";
import { ApiError, type Server, type Task } from "@/lib/api";

const buttonStyles = {
  primary: "bg-accent text-accent-ink hover:opacity-90",
  secondary: "border border-line bg-surface hover:bg-canvas",
  danger: "bg-bad text-surface hover:opacity-90",
};

export function Button({ variant = "secondary", className = "", ...props }: ComponentProps<"button"> & { variant?: keyof typeof buttonStyles }) {
  return (
    <button
      type="button"
      className={`inline-flex min-h-9 items-center justify-center rounded-md px-3 text-sm font-medium disabled:cursor-not-allowed disabled:opacity-50 ${buttonStyles[variant]} ${className}`}
      {...props}
    />
  );
}

const control = "min-h-10 w-full rounded-md border border-line bg-surface px-3 text-sm aria-invalid:border-bad";

type FieldProps = { label: string; error?: string; hint?: string };

function Field({ label, error, hint, children }: FieldProps & { children: (a11y: { id: string; "aria-invalid": boolean; "aria-describedby": string }) => ReactNode }) {
  const id = useId();
  return (
    <div>
      <label htmlFor={id} className="mb-1 block text-sm font-medium">{label}</label>
      {children({ id, "aria-invalid": Boolean(error), "aria-describedby": `${id}-note` })}
      <p id={`${id}-note`} className={`mt-1 text-sm ${error ? "text-bad" : "text-muted"}`}>{error ?? hint}</p>
    </div>
  );
}

export function Input({ label, error, hint, ...props }: FieldProps & ComponentProps<"input">) {
  return <Field {...{ label, error, hint }}>{(a11y) => <input className={control} {...a11y} {...props} />}</Field>;
}

export function Select({ label, error, hint, ...props }: FieldProps & ComponentProps<"select">) {
  return <Field {...{ label, error, hint }}>{(a11y) => <select className={control} {...a11y} {...props} />}</Field>;
}

export function PageHeader({ title, description, action }: { title: string; description: string; action?: ReactNode }) {
  return (
    <header className="mb-6 flex flex-wrap items-start justify-between gap-4">
      <div>
        <h1 className="text-xl font-semibold tracking-tight">{title}</h1>
        <p className="mt-1 text-sm text-muted">{description}</p>
      </div>
      {action}
    </header>
  );
}

export function Panel({ title, children }: { title?: string; children: ReactNode }) {
  return (
    <section className="rounded-lg border border-line bg-surface">
      {title && <h2 className="border-b border-line px-4 py-3 text-sm font-semibold">{title}</h2>}
      {children}
    </section>
  );
}

export function ErrorNote({ error }: { error: Error | null }) {
  if (!error || (error instanceof ApiError && Object.keys(error.fields).length > 0)) return null;
  return <p role="alert" className="rounded-md border border-bad px-3 py-2 text-sm text-bad">{error.message}</p>;
}

export const fieldErrors = (error: Error | null) => (error instanceof ApiError ? error.fields : {});

type ListState<T> = {
  items?: T[];
  error: Error | null;
  hasNextPage: boolean;
  isFetchingNextPage: boolean;
  fetchNextPage: () => unknown;
  refetch: () => unknown;
};

/** Table with its loading, error, empty and "more" states. */
export function DataTable<T extends { id: number }>({ list, columns, empty }: {
  list: ListState<T>;
  columns: { header: string; cell: (item: T) => ReactNode }[];
  empty: string;
}) {
  if (!list.items) {
    return list.error ? (
      <div className="space-y-3 p-4"><ErrorNote error={list.error} /><Button onClick={() => list.refetch()}>Try again</Button></div>
    ) : (
      <p role="status" className="p-4 text-sm text-muted">Loading…</p>
    );
  }
  if (list.items.length === 0) return <p className="p-8 text-center text-sm text-muted">{empty}</p>;
  return (
    <>
      <div className="overflow-x-auto">
        <table className="w-full text-left text-sm">
          <thead className="text-muted">
            <tr>{columns.map((c) => <th key={c.header} scope="col" className="px-4 py-2.5 font-medium whitespace-nowrap">{c.header}</th>)}</tr>
          </thead>
          <tbody>
            {list.items.map((item) => (
              <tr key={item.id} className="border-t border-line">
                {columns.map((c) => <td key={c.header} className="px-4 py-2.5">{c.cell(item)}</td>)}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {list.hasNextPage && (
        <div className="border-t border-line p-3 text-center">
          <Button disabled={list.isFetchingNextPage} onClick={() => list.fetchNextPage()}>Load more</Button>
        </div>
      )}
    </>
  );
}

/** Modal built on the native dialog, which handles focus and Escape. */
export function Dialog({ title, onClose, children }: { title: string; onClose: () => void; children: ReactNode }) {
  const ref = useRef<HTMLDialogElement>(null);
  const titleId = useId();
  useEffect(() => {
    const dialog = ref.current;
    dialog?.showModal();
    return () => dialog?.close();
  }, []);
  return (
    <dialog
      ref={ref}
      aria-labelledby={titleId}
      onCancel={(e) => { e.preventDefault(); onClose(); }}
      // Browsers close it without asking on a second Escape. Reopen it unless the owner removes it.
      onClose={() => { onClose(); ref.current?.showModal(); }}
      className="m-auto w-[min(32rem,calc(100vw-2rem))] rounded-lg border border-line bg-surface p-5 text-ink"
    >
      <h2 id={titleId} className="mb-4 text-base font-semibold">{title}</h2>
      {children}
    </dialog>
  );
}

const statusColor: Record<Task["status"], string> = {
  queued: "text-muted",
  running: "text-warn",
  succeeded: "text-good",
  failed: "text-bad",
  canceled: "text-muted",
};

export function TaskStatus({ task }: { task: Task }) {
  const label = task.status === "running" ? (task.cancel_requested ? "canceling" : `running, ${task.progress}%`) : task.status;
  return <Status color={statusColor[task.status]}>{label}</Status>;
}

const serverLabel: Record<Server["status"], [string, string]> = {
  pending: ["text-muted", "not connected yet"],
  offline: ["text-bad", "offline"],
  warning: ["text-warn", "running low"],
  healthy: ["text-good", "healthy"],
};

export function ServerStatus({ server }: { server: Server }) {
  const [color, label] = serverLabel[server.status];
  return <Status color={color}>{label}</Status>;
}

export function Status({ color, children }: { color: string; children: ReactNode }) {
  return (
    <span className={`inline-flex items-center gap-2 whitespace-nowrap ${color}`}>
      <span aria-hidden className="size-2 rounded-full bg-current" />
      <span className="first-letter:uppercase">{children}</span>
    </span>
  );
}
