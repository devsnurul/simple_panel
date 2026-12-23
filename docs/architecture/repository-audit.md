# Repository audit

Date: 2026-12-23

The GitHub repository was empty: no commits, branches or tags. The local working
folder was empty too. There was therefore no existing stack, functionality,
technical debt or security exposure to assess, and nothing to preserve.

**Conclusion:** establish a new foundation using the preferred stack from the
product brief, with the deviations below.

| Brief | Decision | Reason |
|---|---|---|
| Redis for caching and queues | Not required | [Decision 3](../../DECISIONS.md) |
| Next.js server | Static export | [Decision 2](../../DECISIONS.md) |
| Zustand | Not used | There is no global client state beyond server data |
| shadcn/ui | Small in-house components on native elements | Few components are needed so far |
| Roles and Permissions tables | Defined in code | [Decision 6](../../DECISIONS.md) |
