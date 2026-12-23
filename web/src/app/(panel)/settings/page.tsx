"use client";

import { useMutation } from "@tanstack/react-query";
import { useState } from "react";
import { Sessions } from "@/components/sessions";
import { TwoFactor } from "@/components/two-factor";
import { Button, ErrorNote, fieldErrors, Input, PageHeader, Panel, Select } from "@/components/ui";
import { api, useAccount } from "@/lib/api";
import { readTheme, setTheme, type Theme } from "@/lib/theme";

export default function SettingsPage() {
  // The layout renders this page only in the browser, after the account loads.
  const [theme, choose] = useState<Theme>(() => (typeof window === "undefined" ? "system" : readTheme()));
  const account = useAccount().data;
  return (
    <>
      <PageHeader title="Settings" description={`Your account: ${account?.email}`} />
      <div className="max-w-2xl space-y-6">
        <Panel title="Appearance">
          <div className="p-4">
            <Select label="Theme" value={theme} onChange={(e) => { const next = e.target.value as Theme; setTheme(next); choose(next); }}>
              <option value="system">Match my device</option>
              <option value="light">Light</option>
              <option value="dark">Dark</option>
            </Select>
          </div>
        </Panel>
        <Panel title="Two-factor sign-in"><TwoFactor enabled={account?.two_factor ?? false} /></Panel>
        <Panel title="Where you are signed in"><Sessions /></Panel>
        <Panel title="Password"><PasswordForm /></Panel>
      </div>
    </>
  );
}

function PasswordForm() {
  const [mismatch, setMismatch] = useState(false);
  const change = useMutation({ mutationFn: (body: Record<string, unknown>) => api.send("POST", "/auth/password", body) });
  const errors = fieldErrors(change.error);
  return (
    <form
      className="space-y-3 p-4"
      onSubmit={(e) => {
        e.preventDefault();
        const form = e.currentTarget;
        const values = new FormData(form);
        const differs = values.get("new") !== values.get("repeat");
        setMismatch(differs);
        if (differs) return;
        change.mutate({ password: values.get("current"), new_password: values.get("new") }, { onSuccess: () => form.reset() });
      }}
    >
      <Input label="Current password" name="current" type="password" autoComplete="current-password" required error={errors.password} />
      <Input label="New password" name="new" type="password" autoComplete="new-password" required minLength={12} error={errors.new_password} hint="At least 12 characters." />
      <Input label="Repeat new password" name="repeat" type="password" autoComplete="new-password" required error={mismatch ? "The passwords do not match." : undefined} />
      <ErrorNote error={change.error} />
      {change.isSuccess && <p role="status" className="text-sm text-good">Password changed. Your other sessions were signed out.</p>}
      <Button type="submit" variant="primary" disabled={change.isPending}>Change password</Button>
    </form>
  );
}
