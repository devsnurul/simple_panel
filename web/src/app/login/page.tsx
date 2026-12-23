"use client";

import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useRouter } from "next/navigation";
import { Button, ErrorNote, Input } from "@/components/ui";
import { api, type Account } from "@/lib/api";

export default function LoginPage() {
  const router = useRouter();
  const client = useQueryClient();
  const login = useMutation({
    mutationFn: (form: FormData) =>
      api.send<Account>("POST", "/auth/login", { email: form.get("email"), password: form.get("password") }),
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
        <Input label="Email" name="email" type="email" autoComplete="username" required autoFocus />
        <Input label="Password" name="password" type="password" autoComplete="current-password" required />
        <ErrorNote error={login.error} />
        <Button type="submit" variant="primary" className="w-full" disabled={login.isPending}>
          {login.isPending ? "Signing in…" : "Sign in"}
        </Button>
      </form>
    </main>
  );
}
