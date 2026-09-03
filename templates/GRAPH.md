# Project Graph

## Nodes

- [ ] audit_routes
  **Agent:** tester
  **Scope:** List API routes and their authentication and validation status
  **Depends:** []
  **Writes:** [routes.audit]
  **Locks:** []
  **Verify:**
  - output describes every route

- [ ] check_auth
  **Agent:** tester
  **Scope:** Check authentication middleware coverage
  **Depends:** []
  **Writes:** [auth.audit]
  **Locks:** []

- [ ] summarize
  **Agent:** documenter
  **Scope:** Summarize route and authentication findings in docs/audit-report.md
  **Depends:** [audit_routes, check_auth]
  **Reads:** [routes.audit, auth.audit]
  **Writes:** [summary.report]
  **Locks:** [docs/audit-report.md]
  **Verify:**
  - docs/audit-report.md exists
