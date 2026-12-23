# Threat model

Whoever controls Simple Panel controls every server it manages. Items marked
*(planned)* are requirements for later phases, not current protections.

## Trust boundaries

1. Internet to control plane: everything received is untrusted.
2. Control plane to database: trusted, but a leaked dump must not reveal passwords,
   sessions or credentials.
3. Control plane to agent: the agent proves its key, the control plane its TLS
   certificate. Neither trusts the content the other sends.
4. Agent to host: an unprivileged user limited to typed operations. A separate root
   executor is *(planned)*.
5. Deployed application to host *(planned)*: untrusted code.

## Threats and controls

| Threat | Control |
|---|---|
| Changed or damaged download during installation | HTTPS only, checksums from the same release checked before anything is replaced, build attestations for manual checks. A compromised GitHub account is not covered. |
| Fresh install claimed by a stranger | First owner needs shell access; there is no web setup |
| Password guessing | Argon2id, limits per address and per address and account, same response and similar work for unknown accounts |
| Stolen password | Optional two-factor codes; each works once; ten wrong ones per account in 15 minutes, counted in the database |
| Two-factor bypass from an open session | Setting up needs the password, turning off needs the password and a code |
| Losing the second factor | Ten single-use recovery codes, hashed; reset by a higher role or from the command line, audited |
| Memory exhaustion through login | Bounded concurrent password hashing, body size limits |
| Session theft | `HttpOnly`, `Secure`, `SameSite=Strict` cookie; hashed at rest; idle and absolute expiry; users can see and end their sessions |
| Cross-site request forgery | `SameSite=Strict` plus an origin check on every unsafe method |
| Cross-site scripting | React escaping; content security policy with script hashes; no inline handlers |
| SQL injection | Parameterized queries only |
| Privilege escalation | Server-side permission per route; nobody can manage a role equal to or above their own, except owners |
| Losing all access | The last active owner cannot be demoted or deactivated |
| Forged client address | Forwarding headers are used only from configured proxies |
| Secrets in logs | Request bodies and query strings are not logged; tasks must not log secrets |
| Stolen or guessed enrollment token | 128 random bits or more, single use, 15 minutes, stored hashed, rate limited, enrollment audited |
| Recorded agent sign-in used again | Signature over a fresh nonce for every connection |
| Copied agent key | Key rotation, immediate revocation, only one connection per server |
| Compromised managed server | It can only report about itself; reports are validated, size-limited and rate-limited |
| Compromised control plane | The agent accepts registered operations only, validates input again and honors a local deny list |
| Agent redirected to another host | HTTPS required, redirects refused |
| Command injection | Typed operations, argument lists, no shell |
| AI client doing more than its user may | Role, tool, server and connection checked in the control plane on every request; no tool changes access |
| Instructions hidden in server data misleading an AI model | Limits do not depend on the model; all tools are read-only; data is described to it as untrusted |
| Stolen AI token | One hour of access, bound to this panel, hashed at rest, immediate revocation; reuse of a code or refresh token ends the connection |
| AI authorization code intercepted | PKCE required, exact redirect address, five minutes, single use |
| Tricking a user into connecting an attacker's client | Consent page behind sign-in, protected from framing and cross-site requests; shows whether the identity is verified and where the answer goes |
| Request forgery through client metadata addresses | HTTPS to public addresses only, checked on the resolved address; no redirects; size and time limits |
| Request forgery through webhooks and Git URLs *(planned)* | Resolve, reject private ranges, pin the resolved address |
| Path traversal *(planned)* | Go `os.Root` for all managed directories |
| Stored credential theft | AES-256-GCM with a key kept outside the database, bound to the record |
| Malicious build *(planned)* | Isolated container, resource limits, no access to panel networks |
| Tampered agent update *(planned)* | Signed releases checked before install |

## Accepted for now

- Data an AI client reads leaves the panel and is handled by its provider. The user decides
  this when connecting it.
- Anyone who reaches the panel can register an AI client. That grants nothing, is rate
  limited, and unused ones are deleted.
- Two-factor sign-in is optional. **Operations that change a managed server must
  require it.** Codes can still be phished by a fake sign-in page.
- Someone who knows a password can block that account's authenticator codes for 15 minutes
  at a time. Recovery codes still work.
- An enrollment token appears in the process list while the enroll command runs. It is
  used up by that command.
- TLS may end at a proxy in front of the control plane, which must then be trusted.
- Someone with database write access can alter the audit trail.
- Rate limits reset when the process restarts.
- An attacker spread over many addresses is limited only per address.
