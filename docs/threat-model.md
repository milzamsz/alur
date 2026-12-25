# Threat model

This describes the design and its known gaps. The authors wrote it; nobody independent has reviewed it, and it is not a
certification. Report a vulnerability as [SECURITY.md](../SECURITY.md) explains.

## What is protected

| Data | Kept |
|---|---|
| Projects, work items, comments, pages, attachments, names and e-mail addresses | PostgreSQL and the private bucket |
| Sessions, API tokens, OAuth tokens, sign-in links | PostgreSQL, as hashes only |
| Webhook secrets, GitHub webhook secrets and the model keys a workspace adds | PostgreSQL, **not encrypted by Alur** |
| Provider secrets, SMTP password, storage keys | the environment of the server |

## Trust boundaries

Everything from the internet is untrusted: browsers, API clients, MCP clients and webhook senders. The server trusts its
database, its environment, the header named in `CLIENT_IP_HEADER`, and the holder of `COLLAB_INTERNAL_SECRET`.

## Threats and controls

| Threat | Controls |
|---|---|
| Guessing or reusing a sign-in link, or finding out who has an account | links are hashed, short-lived and work once; limits per address and per caller; the answer is the same for every address |
| Strangers making accounts on a private server | `SIGNUP=invite`: only invited addresses and operators get an account, checked where the account is made. **Off by default** |
| Taking over an account through a sign-in provider | PKCE, a `state` tied to the browser, a nonce for OpenID Connect, and only verified addresses |
| Session theft and CSRF | `HttpOnly`, `SameSite=Lax` and `Secure` cookies; a CSRF token and an `Origin` check on every change |
| Reaching another workspace or a private project | every query carries the workspace; one policy in `internal/tenant`; tests from another workspace |
| A leaked API token | bound to one workspace, read or read-and-write, revocable, and revoked when the person leaves |
| An AI agent misled by the text it reads | an agent has only its token's rights; archiving a project, changing who can see it, inviting people, and deleting labels, modules or states wait until a person approves that exact action in the app |
| Injection | bound SQL parameters, unknown JSON fields refused, request size limits, strict content security policy |
| Using webhooks or model addresses to reach the private network | private addresses are refused in production |
| Forged payment notifications | the signature is checked first, amounts must match exactly, and each notification is applied once |
| Overload | rate limits, page limits, and a cap on live connections |
| A tampered dependency | pinned versions and lock files, govulncheck, and CI actions pinned by commit |

## Known gaps

- Workspace isolation is enforced by the application. PostgreSQL row-level security is not used as a second layer.
- Webhook secrets and workspace model keys are readable by anyone who can read the database or a backup of it. Protect
  both, and encrypt backups.
- Rate limits count per process, so several servers multiply them. Put a limit in your proxy as well.
- MCP tools that write but can be undone, such as editing a work item, run without approval.
- There is no built-in export or deletion of a person's data on request.
- The provided backup covers the database, not the attachment bucket.
- Files of deleted workspaces, purged work items and deleted conversations stay in the private bucket for 7 days.
