"use client";

import { useMutation, useQuery } from "@tanstack/react-query";
import { useRouter, useSearchParams } from "next/navigation";
import { Suspense, useEffect, useState } from "react";
import { Button, ErrorNote } from "@/components/ui";
import { api, isUnauthenticated, useAccount, useList, type AIConsent, type Server } from "@/lib/api";

const parameters = ["response_type", "client_id", "redirect_uri", "state", "resource", "code_challenge", "code_challenge_method"];

/** Where an AI application sends its user to ask for access (OAuth authorization endpoint). */
export default function ConnectPage() {
  return <Suspense><Connect /></Suspense>; // needed to read the query in a static page
}

function Connect() {
  const router = useRouter();
  const query = useSearchParams();
  const account = useAccount();
  const signedOut = isUnauthenticated(account.error);
  useEffect(() => {
    if (signedOut) router.replace(`/login?next=${encodeURIComponent(`/connect?${query}`)}`);
  }, [signedOut, router, query]);

  return (
    <main className="grid min-h-dvh place-items-center p-4">
      <div className="w-full max-w-md space-y-4 rounded-lg border border-line bg-surface p-6 text-sm">
        {account.data ? <Consent email={account.data.email} request={Object.fromEntries(parameters.map((name) => [name, query.get(name) ?? ""]))} /> : account.error && !signedOut ? <ErrorNote error={account.error} /> : <p role="status" className="text-muted">Loading…</p>}
      </div>
    </main>
  );
}

function Consent({ email, request }: { email: string; request: Record<string, string> }) {
  const consent = useQuery({
    queryKey: ["consent", request],
    queryFn: () => api.send<AIConsent>("POST", "/ai/authorization/check", request),
    retry: false,
    refetchOnWindowFocus: false,
  });
  const servers = useList<Server>("/servers?limit=200");
  const [chosen, setChosen] = useState<number[] | null>(null);
  const decide = useMutation({
    mutationFn: (approve: boolean) =>
      api.send<{ redirect_url: string }>("POST", "/ai/authorization", { request, approve, server_ids: approve ? chosen : null }),
    onSuccess: ({ redirect_url }) => window.location.assign(redirect_url),
  });

  if (consent.error) return <><h1 className="text-lg font-semibold">This application cannot connect</h1><ErrorNote error={consent.error} /></>;
  if (!consent.data) return <p role="status" className="text-muted">Loading…</p>;
  const { client_name, verified_host, redirect_host, local, tools } = consent.data;
  const busy = decide.isPending || decide.isSuccess;
  return (
    <>
      <h1 className="text-lg font-semibold">Connect {client_name}?</h1>
      <p>It wants to read information about your servers on behalf of <strong>{email}</strong>.</p>
      <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 rounded-md bg-canvas p-3">
        <dt className="text-muted">Identity</dt>
        <dd className="wrap-anywhere">{verified_host ? `Published by ${verified_host}` : "Not verified. The name was chosen by the application."}</dd>
        <dt className="text-muted">Returns to</dt>
        <dd className="break-all">{redirect_host}</dd>
      </dl>
      <p className="rounded-md border border-warn px-3 py-2">
        {local
          ? "The answer goes to a program on this computer. Continue only if you just started connecting it yourself."
          : `Continue only if you trust ${redirect_host} and just started connecting it yourself.`}
      </p>
      <details>
        <summary className="cursor-pointer">It can use {tools.length} read-only tools. It cannot change anything.</summary>
        <ul className="mt-2 list-disc space-y-1 pl-5 text-muted">{tools.map((t) => <li key={t.name}>{t.description}</li>)}</ul>
      </details>
      <fieldset className="space-y-2">
        <legend className="mb-1 font-medium">Servers it can see</legend>
        <label className="flex items-center gap-2"><input type="radio" name="servers" checked={chosen === null} onChange={() => setChosen(null)} />All, including ones added later</label>
        <label className="flex items-center gap-2"><input type="radio" name="servers" checked={chosen !== null} onChange={() => setChosen([])} />Only these</label>
        {chosen !== null && (
          <div className="max-h-48 space-y-2 overflow-y-auto pl-6">
            {servers.items?.map((s) => (
              <label key={s.id} className="flex items-center gap-2">
                <input type="checkbox" checked={chosen.includes(s.id)} onChange={(e) => setChosen(e.target.checked ? [...chosen, s.id] : chosen.filter((id) => id !== s.id))} />
                {s.name}
              </label>
            ))}
            {servers.items?.length === 0 && <p className="text-muted">There are no servers yet.</p>}
            {servers.hasNextPage && <Button onClick={() => servers.fetchNextPage()}>Load more</Button>}
          </div>
        )}
      </fieldset>
      <ErrorNote error={servers.error ?? decide.error} />
      <div className="flex justify-end gap-2">
        <Button disabled={busy} onClick={() => decide.mutate(false)}>Refuse</Button>
        <Button variant="primary" disabled={busy || chosen?.length === 0} onClick={() => decide.mutate(true)}>Connect</Button>
      </div>
    </>
  );
}
