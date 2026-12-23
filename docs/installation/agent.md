# Installing the agent

The agent is installed by hand for now. It needs Linux with systemd 246 or newer, for example Ubuntu 22.04 or Debian 11.
It opens no ports.

The control plane must be reachable over HTTPS with a certificate the server trusts.
Plain HTTP is accepted only when both run on the same machine. A proxy in front of the
control plane must allow WebSocket upgrades for `/api/v1/agent/connect` and keep idle
connections open for at least 60 seconds.

1. On the server, download, check and unpack `simplepanel-agent_VERSION_linux_ARCH.tar.gz` as
   described for the [panel](release.md). It contains the program and its service file. To build
   from source instead, run `make agent` and use `installers/agent/simplepanel-agent.service`.
2. In the unpacked directory:

   ```bash
   sudo install -m 755 simplepanel-agent /usr/local/bin/simplepanel-agent
   sudo install -m 644 simplepanel-agent.service /etc/systemd/system/
   sudo useradd --system --shell /usr/sbin/nologin simplepanel-agent
   sudo install -d -o simplepanel-agent -g simplepanel-agent -m 700 /var/lib/simplepanel-agent
   sudo systemctl daemon-reload
   ```

3. In the panel, open **Servers**, choose **Add server** and run the commands shown.
   They enroll the agent and start it.

## Configuration

Optional, in `/etc/simplepanel-agent.env`:

| Variable | Meaning |
|---|---|
| `SIMPLEPANEL_AGENT_DISABLED_OPERATIONS` | Comma-separated [operations](../architecture/agent.md#operations) this server refuses, whatever the control plane asks |
| `SIMPLEPANEL_AGENT_DIR` | Where the key is stored. Default `/var/lib/simplepanel-agent` |

## Upgrading and removing

To upgrade, replace the binary and restart the service. The key is kept.

To remove, first remove the server in the panel, which revokes its key at once. Then
disable the service and delete the binary, the unit and the state directory.

## Troubleshooting

Run `journalctl -u simplepanel-agent`.

- **"rejected this agent's key":** the server was removed, or another agent enrolled in
  its place. Choose **Replace agent** in the panel and run the new commands.
- **Certificate errors:** the server does not trust the panel's certificate.
- **The service does not start and logs nothing:** the server is not enrolled yet.
