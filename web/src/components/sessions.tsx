"use client";

import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Button, DataTable, ErrorNote } from "@/components/ui";
import { api, formatTime, useList, type Session } from "@/lib/api";

/** A rough name for a device. Order matters: many browsers also claim to be Chrome or Safari. */
export function deviceName(userAgent: string) {
  const find = (names: [RegExp, string][]) => names.find(([pattern]) => pattern.test(userAgent))?.[1];
  const browser = find([[/Edg/, "Edge"], [/OPR/, "Opera"], [/Firefox|FxiOS/, "Firefox"], [/Chrome|CriOS/, "Chrome"], [/Safari/, "Safari"]]);
  const system = find([[/iPhone/, "iPhone"], [/iPad/, "iPad"], [/Android/, "Android"], [/Windows/, "Windows"], [/Mac OS/, "macOS"], [/Linux|CrOS/, "Linux"]]);
  return browser && system ? `${browser} on ${system}` : (browser ?? system ?? "Unknown device");
}

export function Sessions() {
  const client = useQueryClient();
  const sessions = useList<Session>("/auth/sessions");
  const end = useMutation({
    mutationFn: (id?: number) => api.send("DELETE", id ? `/auth/sessions/${id}` : "/auth/sessions"),
    onSettled: () => client.invalidateQueries({ queryKey: ["list", "/auth/sessions"] }),
  });
  return (
    <>
      <DataTable
        list={sessions}
        empty="No sessions."
        columns={[
          { header: "Device", cell: (s) => <><p className="font-medium whitespace-nowrap">{deviceName(s.user_agent)}</p><p className="text-muted">{s.ip ?? "Unknown address"}</p></> },
          { header: "Signed in", cell: (s) => <span className="whitespace-nowrap">{formatTime(s.created_at)}</span> },
          { header: "Last active", cell: (s) => <span className="whitespace-nowrap">{formatTime(s.last_seen_at)}</span> },
          { header: "Actions", cell: (s) => s.current
            ? <span className="whitespace-nowrap text-muted">This device</span>
            : <Button aria-label={`Sign out ${deviceName(s.user_agent)}`} disabled={end.isPending} onClick={() => end.mutate(s.id)}>Sign out</Button> },
        ]}
      />
      <div className="space-y-3 border-t border-line p-4">
        <p className="text-sm text-muted">See one you do not recognize? Sign it out and change your password.</p>
        <ErrorNote error={end.error} />
        <Button disabled={end.isPending || !sessions.items || (sessions.items.length < 2 && !sessions.hasNextPage)} onClick={() => end.mutate(undefined)}>Sign out all other sessions</Button>
      </div>
    </>
  );
}
