"use client";

import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { Button, ErrorNote, fieldErrors, Input } from "@/components/ui";
import { api, ApiError, type Account } from "@/lib/api";

const needsCode = (error: Error | null) => error instanceof ApiError && error.code === "two_factor_required";

export default function LoginPage() {
  const router = useRouter();
  const client = useQueryClient();
  const [askCode, setAskCode] = useState(false);
  const login = useMutation({
    mutationFn: (form: FormData) =>
      api.send<Account>("POST", "/auth/login", { email: form.get("email"), password: form.get("password"), code: form.get("code") ?? "" }),
    onError: (error) => { if (needsCode(error)) setAskCode(true); },
    onSuccess: (account) => {
      client.setQueryData(["me"], account);
      // Only the consent page may be returned to, so a link cannot send people elsewhere.
      const next = new URLSearchParams(window.location.search).get("next") ?? "";
      router.replace(next.startsWith("/connect?") ? next : "/");
    },
  });

  return (
    <main className="grid min-h-dvh place-items-center p-4">
      <form
        className="w-full max-w-sm space-y-4 rounded-lg border border-line bg-surface p-6"
        onSubmit={(e) => { e.preventDefault(); login.mutate(new FormData(e.currentTarget)); }}
      >
        <h1 className="text-lg font-semibold">Sign in to Simple Panel</h1>
        {/* Hidden, not removed: the password is sent again together with the code. */}
        <div className={askCode ? "hidden" : "space-y-4"}>
          <Input label="Email" name="email" type="email" autoComplete="username" required autoFocus />
          <Input label="Password" name="password" type="password" autoComplete="current-password" required />
        </div>
        {askCode && (
          <Input label="Two-factor code" name="code" autoComplete="one-time-code" required autoFocus error={fieldErrors(login.error).code}
            hint="From your authenticator app, or a recovery code." />
        )}
        {!needsCode(login.error) && <ErrorNote error={login.error} />}
        <Button type="submit" variant="primary" className="w-full" disabled={login.isPending}>
          {login.isPending ? "Signing in…" : "Sign in"}
        </Button>
        {askCode && <Button className="w-full" onClick={() => { login.reset(); setAskCode(false); }}>Back</Button>}
      </form>
    </main>
  );
}
