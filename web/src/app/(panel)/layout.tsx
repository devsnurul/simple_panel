"use client";

import { useMutation, useQueryClient } from "@tanstack/react-query";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { useEffect, type ReactNode } from "react";
import { Button, ErrorNote } from "@/components/ui";
import { api, isUnauthenticated, useAccount, type Permission } from "@/lib/api";

const nav: { href: string; label: string; needs?: Permission }[] = [
  { href: "/", label: "Overview" },
  { href: "/servers", label: "Servers", needs: "servers.read" },
  { href: "/tasks", label: "Tasks", needs: "tasks.read" },
  { href: "/ai", label: "AI & MCP", needs: "ai.connect" },
  { href: "/users", label: "Users & access", needs: "users.read" },
  { href: "/audit", label: "Audit log", needs: "audit.read" },
  { href: "/settings", label: "Settings" },
];

export default function PanelLayout({ children }: { children: ReactNode }) {
  const router = useRouter();
  const pathname = usePathname();
  const client = useQueryClient();
  const { data: account, error, refetch } = useAccount();
  const signedOut = isUnauthenticated(error);
  const logout = useMutation({
    mutationFn: () => api.send("POST", "/auth/logout"),
    onSuccess: () => { client.clear(); router.replace("/login"); },
  });

  useEffect(() => {
    if (signedOut) { client.clear(); router.replace("/login"); }
  }, [signedOut, client, router]);

  if (!account || signedOut) {
    return (
      <main className="grid min-h-dvh place-content-center gap-3 p-6">
        {error && !signedOut ? <><ErrorNote error={error} /><Button onClick={() => refetch()}>Try again</Button></> : <p role="status" className="text-sm text-muted">Loading…</p>}
      </main>
    );
  }

  const allowed = nav.filter((item) => !item.needs || account.permissions.includes(item.needs));
  const current = nav.find((item) => (item.href === "/" ? pathname === "/" : pathname.startsWith(item.href)));
  return (
    <div className="min-h-dvh md:grid md:grid-cols-[14rem_1fr]">
      <aside className="flex flex-col border-b border-line bg-surface md:sticky md:top-0 md:h-dvh md:border-r md:border-b-0">
        <p className="px-4 pt-4 font-semibold tracking-tight md:pb-4">Simple Panel</p>
        <nav aria-label="Main" className="flex gap-1 overflow-x-auto p-2 md:flex-col">
          {allowed.map((item) => (
            <Link
              key={item.href}
              href={item.href}
              aria-current={item === current ? "page" : undefined}
              className="rounded-md px-3 py-2 text-sm whitespace-nowrap text-muted hover:text-ink aria-[current=page]:bg-canvas aria-[current=page]:font-medium aria-[current=page]:text-ink"
            >
              {item.label}
            </Link>
          ))}
        </nav>
        <div className="flex items-center justify-between gap-2 border-t border-line p-3 md:mt-auto">
          <div className="min-w-0 text-sm">
            <p className="truncate font-medium">{account.name}</p>
            <p className="truncate text-muted capitalize">{account.role}</p>
          </div>
          <Button disabled={logout.isPending} onClick={() => logout.mutate()}>Sign out</Button>
        </div>
      </aside>
      <main className="mx-auto w-full max-w-6xl min-w-0 p-4 md:p-8">
        {!current?.needs || account.permissions.includes(current.needs)
          ? children
          : <p className="text-sm text-muted">Your role does not include access to this page.</p>}
      </main>
    </div>
  );
}
