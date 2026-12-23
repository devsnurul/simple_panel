"use client";

import { useMutation, useQueryClient } from "@tanstack/react-query";
import { QRCodeSVG } from "qrcode.react";
import { useState } from "react";
import { Button, Dialog, ErrorNote, fieldErrors, Input, Status } from "@/components/ui";
import { api, type TwoFactorSetup } from "@/lib/api";

export function TwoFactor({ enabled }: { enabled: boolean }) {
  const [dialog, setDialog] = useState<"on" | "off">();
  return (
    <div className="space-y-3 p-4 text-sm">
      <Status color={enabled ? "text-good" : "text-warn"}>{enabled ? "on" : "off"}</Status>
      <p className="text-muted">
        {enabled
          ? "Signing in needs a code from your authenticator app. To get new recovery codes, turn this off and on again."
          : "Protect your account with a code from an authenticator app, so that a stolen password is not enough."}
      </p>
      <Button variant={enabled ? "secondary" : "primary"} onClick={() => setDialog(enabled ? "off" : "on")}>
        {enabled ? "Turn off" : "Set up two-factor sign-in"}
      </Button>
      {dialog === "on" && <TurnOn onClose={() => setDialog(undefined)} />}
      {dialog === "off" && <TurnOff onClose={() => setDialog(undefined)} />}
    </div>
  );
}

function useRefresh() {
  const client = useQueryClient();
  return () => Promise.all([client.invalidateQueries({ queryKey: ["me"] }), client.invalidateQueries({ queryKey: ["list", "/auth/sessions"] })]);
}

function TurnOn({ onClose }: { onClose: () => void }) {
  const refresh = useRefresh();
  const start = useMutation({ mutationFn: (password: unknown) => api.send<TwoFactorSetup>("POST", "/auth/two-factor", { password }) });
  const confirm = useMutation({ mutationFn: (code: unknown) => api.send<{ recovery_codes: string[] }>("POST", "/auth/two-factor/confirm", { code }) });

  if (confirm.data) {
    // The account is refreshed on closing, because that would close this dialog.
    return <RecoveryCodes codes={confirm.data.recovery_codes} onClose={() => { onClose(); refresh(); }} />;
  }
  if (!start.data) {
    return (
      <Dialog title="Set up two-factor sign-in" onClose={onClose}>
        <form key="password" className="space-y-3" onSubmit={(e) => { e.preventDefault(); start.mutate(new FormData(e.currentTarget).get("password")); }}>
          <Input label="Current password" name="password" type="password" autoComplete="current-password" required autoFocus error={fieldErrors(start.error).password} />
          <ErrorNote error={start.error} />
          <Actions onClose={onClose} busy={start.isPending} label="Continue" />
        </form>
      </Dialog>
    );
  }
  return (
    <Dialog title="Set up two-factor sign-in" onClose={onClose}>
      <form key="code" className="space-y-3 text-sm" onSubmit={(e) => { e.preventDefault(); confirm.mutate(new FormData(e.currentTarget).get("code")); }}>
        <p>Scan this with an authenticator app, then enter the code it shows.</p>
        <QRCodeSVG value={start.data.uri} size={200} marginSize={4} className="mx-auto rounded-md" title="QR code for your authenticator app" />
        <details>
          <summary className="cursor-pointer">Cannot scan it?</summary>
          <p className="mt-2">Add an account by hand with this key:</p>
          <code className="mt-1 block rounded-md border border-line bg-canvas p-3 text-xs break-all select-all">{start.data.secret}</code>
        </details>
        <Input label="Code" name="code" inputMode="numeric" autoComplete="one-time-code" required autoFocus error={fieldErrors(confirm.error).code} />
        <ErrorNote error={confirm.error} />
        <Actions onClose={onClose} busy={confirm.isPending} label="Turn on" />
      </form>
    </Dialog>
  );
}

function RecoveryCodes({ codes, onClose }: { codes: string[]; onClose: () => void }) {
  const [saved, setSaved] = useState(false);
  // Escape must not close this before the codes are saved: they are never shown again.
  return (
    <Dialog title="Save your recovery codes" onClose={() => saved && onClose()}>
      <div className="space-y-3 text-sm">
        <p>Two-factor sign-in is on. If you lose your device, each of these codes signs you in once. Keep them somewhere safe, away from your password. They are not shown again.</p>
        <pre className="rounded-md border border-line bg-canvas p-3 text-center font-mono select-all">{codes.join("\n")}</pre>
        <label className="flex items-center gap-2">
          <input type="checkbox" className="size-4 accent-accent" checked={saved} onChange={(e) => setSaved(e.target.checked)} />
          I have saved these codes
        </label>
        <div className="flex justify-end"><Button variant="primary" disabled={!saved} onClick={onClose}>Done</Button></div>
      </div>
    </Dialog>
  );
}

function TurnOff({ onClose }: { onClose: () => void }) {
  const refresh = useRefresh();
  const disable = useMutation({
    mutationFn: (form: FormData) => api.send("POST", "/auth/two-factor/disable", Object.fromEntries(form)),
    onSuccess: () => { onClose(); return refresh(); },
  });
  const errors = fieldErrors(disable.error);
  return (
    <Dialog title="Turn off two-factor sign-in?" onClose={onClose}>
      <form className="space-y-3" onSubmit={(e) => { e.preventDefault(); disable.mutate(new FormData(e.currentTarget)); }}>
        <p className="text-sm">Your password alone will be enough to sign in, and your recovery codes stop working.</p>
        <Input label="Current password" name="password" type="password" autoComplete="current-password" required error={errors.password} />
        <Input label="Code" name="code" autoComplete="one-time-code" required error={errors.code} hint="From your authenticator app, or a recovery code." />
        <ErrorNote error={disable.error} />
        <Actions onClose={onClose} busy={disable.isPending} label="Turn off" danger />
      </form>
    </Dialog>
  );
}

function Actions({ onClose, busy, label, danger }: { onClose: () => void; busy: boolean; label: string; danger?: boolean }) {
  return (
    <div className="flex justify-end gap-2">
      <Button onClick={onClose}>Cancel</Button>
      <Button type="submit" variant={danger ? "danger" : "primary"} disabled={busy}>{label}</Button>
    </div>
  );
}
