"use client";

import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { Button } from "@/components/ui";
import { api, formatTime, type Enrollment, type Server } from "@/lib/api";

/** Shows a new token once and, for a new server, waits for its agent. */
export function EnrollmentSteps({ enrollment, onClose }: { enrollment: Enrollment; onClose: () => void }) {
  const [copied, setCopied] = useState<boolean>();
  const isNew = enrollment.server.status === "pending";
  const { data: server } = useQuery({
    queryKey: ["server", enrollment.server.id],
    queryFn: () => api.get<Server>(`/servers/${enrollment.server.id}`),
    refetchInterval: 2000,
    enabled: isNew,
  });
  const connected = isNew && (server?.status === "healthy" || server?.status === "warning");
  const commands = enrollment.installer_url
    ? `curl -fsSL ${enrollment.installer_url} | sudo bash -s -- agent --url ${window.location.origin} --token ${enrollment.token}`
    : [
      `sudo -u simplepanel-agent simplepanel-agent enroll -url ${window.location.origin} -token ${enrollment.token}`,
      "sudo systemctl enable simplepanel-agent",
      "sudo systemctl restart simplepanel-agent",
    ].join("\n");

  async function copy() {
    // The clipboard is unavailable without HTTPS and can be blocked.
    setCopied(await navigator.clipboard?.writeText(commands).then(() => true, () => false) ?? false);
  }

  return (
    <div className="space-y-4 text-sm">
      <p>
        {enrollment.installer_url
          ? "Run this command on the server. It installs the agent and connects it:"
          : "Install the agent on the server as described in the documentation, then run these commands there:"}
      </p>
      <pre className="overflow-x-auto rounded-md border border-line bg-canvas p-3 text-xs break-all whitespace-pre-wrap select-all">{commands}</pre>
      <p className="text-muted">The token works once, until {formatTime(enrollment.expires_at)}. It is not shown again.</p>
      {isNew && (
        <p role="status" className={connected ? "text-good" : "text-muted"}>
          {connected ? "The server is connected." : "Waiting for the server to connect…"}
        </p>
      )}
      <div className="flex items-center justify-end gap-2">
        <span role="status" className="text-muted">{copied === true ? "Copied" : copied === false ? "Select the text to copy it." : ""}</span>
        <Button onClick={copy}>{enrollment.installer_url ? "Copy command" : "Copy commands"}</Button>
        <Button variant="primary" onClick={onClose}>Done</Button>
      </div>
    </div>
  );
}
