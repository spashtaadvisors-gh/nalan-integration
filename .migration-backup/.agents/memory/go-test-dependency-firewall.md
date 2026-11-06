---
name: Go test dependency firewall
description: Replit's package firewall may block vulnerable pinned Go modules during test setup.
---

Go test runs in this workspace were blocked by the package firewall when fetching `golang.org/x/crypto v0.23.0` and `github.com/jackc/pgx/v5 v5.5.5`, both flagged for critical CVEs.

**Why:** The security registry denies these downloads before the affected services can compile, so test failures can be environmental rather than code regressions.

**How to apply:** Do not bypass the firewall. Before rerunning affected service tests, update the blocked dependencies to safe versions and coordinate any required Go builder image upgrades; then run the suites again.
