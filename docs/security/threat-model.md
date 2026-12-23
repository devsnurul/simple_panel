# Threat model

Whoever controls Simple Panel controls every server it manages. Items marked
*(planned)* are requirements for later phases, not current protections.

## Trust boundaries

1. Internet to control plane: everything received is untrusted.
2. Control plane to database: trusted, but a leaked dump must not reveal passwords,
   sessions or credentials.
3. Control plane to agent *(planned)*: each side authenticates the other.
4. Agent to host *(planned)*: privileged, limited to typed operations.
5. Deployed application to host *(planned)*: untrusted code.

## Threats and controls

| Threat | Control |
|---|---|
| Fresh install claimed by a stranger | First owner needs shell access; there is no web setup |
| Password guessing | Argon2id, limits per address and per address and account, same response and similar work for unknown accounts |
| Memory exhaustion through login | Bounded concurrent password hashing, body size limits |
| Session theft | `HttpOnly`, `Secure`, `SameSite=Strict` cookie; hashed at rest; idle and absolute expiry |
| Cross-site request forgery | `SameSite=Strict` plus an origin check on every unsafe method |
| Cross-site scripting | React escaping; content security policy with script hashes; no inline handlers |
| SQL injection | Parameterized queries only |
| Privilege escalation | Server-side permission per route; nobody can manage a role equal to or above their own, except owners |
| Losing all access | The last active owner cannot be demoted or deactivated |
| Forged client address | Forwarding headers are used only from configured proxies |
| Secrets in logs | Request bodies and query strings are not logged; tasks must not log secrets |
| Command injection *(planned)* | Typed operations, argument lists, no shell |
| Request forgery through webhooks and Git URLs *(planned)* | Resolve, reject private ranges, pin the resolved address |
| Path traversal *(planned)* | Go `os.Root` for all managed directories |
| Stored credential theft *(planned)* | AES-256-GCM with a key kept outside the database |
| Malicious build *(planned)* | Isolated container, resource limits, no access to panel networks |
| Tampered agent update *(planned)* | Signed releases checked before install |

## Accepted for now

- No multi-factor authentication. **Required before the first release that manages
  a server.**
- Someone with database write access can alter the audit trail.
- Rate limits reset when the process restarts.
- An attacker spread over many addresses is limited only per address.
