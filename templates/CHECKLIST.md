# Project Checklist

Each item defines its scope, agent type, and verification conditions. The orchestrator dispatches the assigned agent, gates the output, then dispatches a **reviewer** to verify the work. Items are marked `[x]` only after the reviewer reports PASS.

**Review loop:** agent → gate → reviewer → PASS (mark done) or FAIL (re-dispatch agent with fixes → re-review). Max 3 retries per item before BLOCKED.

## Phase 1: Foundation

- [ ] 1.1 Project scaffold and configuration
  **Agent:** implementer
  **Scope:** Create directory structure per AGENTS.md. Init package manager, linting, type checking. All config files present and valid.
  **Parallel:** no
  **Verify:**
  - `git status` shows scaffolded files
  - Project commands from AGENTS.md exit 0 (e.g., `[PROJECT_LINT_COMMAND]`, `[PROJECT_TYPE_CHECK_COMMAND]`)

- [ ] 1.2 Architecture and design docs
  **Agent:** architect
  **Scope:** Architecture decision records, API contracts, data model, component tree. Write to `docs/architecture/`.
  **Parallel:** no
  **Verify:**
  - All docs exist at specified paths
  - No TODOs or placeholders remain in any doc
  - Files are non-empty and follow AGENTS.md conventions

## Phase 2: Visual Design

- [ ] 2.1 Design system and tokens
  **Agent:** designer
  **Scope:** Visual identity (colors, typography, spacing, shape language). Complete design tokens as JSON. Custom, non-generic palette — no default framework colors.
  **Parallel:** no
  **Verify:**
  - Design tokens document exists at the specified path
  - Colors are custom (not framework defaults)
  - Type scale has explicit sizes and line-heights
  - Spacing system is defined with named tokens

- [ ] 2.2 Component specifications
  **Agent:** designer
  **Scope:** Every UI component with all states specified (rest, hover, active, focus, disabled, loading, empty, error). Per-platform variants where applicable.
  **Parallel:** no
  **Verify:**
  - Component spec covers every interactive element from architect's component tree
  - No state is skipped for any component — check loading, empty, error for each
  - Implementer has exact visual specs (no guesswork required)

- [ ] 2.3 Layout and motion design
  **Agent:** designer
  **Scope:** Grid system per breakpoint, page templates, navigation patterns, animation/motion specs, accessibility requirements.
  **Parallel:** yes
  **Parallel-with:** 1.2
  **Verify:**
  - Layout docs cover all breakpoints from AGENTS.md
  - Motion specs include durations, easings, and reduced-motion alternatives
  - Accessibility requirements meet AA minimum (contrast ratios, focus states, labels)

## Phase 3: Core Implementation

- [ ] 3.1 Data layer
  **Agent:** implementer
  **Scope:** Database schema, migrations, models, seed data. All tables and relationships defined.
  **Parallel:** no
  **Verify:**
  - Migrations run cleanly with no errors
  - Seed data loads without errors
  - `[PROJECT_TYPE_CHECK_COMMAND]` exits 0

- [ ] 3.2 API / backend core
  **Agent:** implementer
  **Scope:** Endpoints matching API contracts from Phase 1. Auth, validation, error handling.
  **Parallel:** no
  **Verify:**
  - All endpoints return expected shapes (run `[PROJECT_TEST_COMMAND]`)
  - Auth flow works — protected routes reject unauthenticated requests
  - Test suite exits 0 with no skipped tests

- [ ] 3.3 Frontend / UI core
  **Agent:** implementer
  **Scope:** Pages, components, routing. Must match designer's component specs and tokens from Phase 2 exactly. All states handled per design.
  **Parallel:** yes
  **Parallel-with:** 3.1, 3.2
  **Verify:**
  - `[PROJECT_BUILD_COMMAND]` succeeds
  - `[PROJECT_TYPE_CHECK_COMMAND]` exits 0
  - `[PROJECT_LINT_COMMAND]` exits 0

## Phase 4: Testing

- [ ] 4.1 Unit tests
  **Agent:** tester
  **Scope:** All pure functions, utilities, hooks. Edge cases and error paths.
  **Parallel:** no
  **Verify:**
  - `[PROJECT_TEST_COMMAND]` exits 0
  - Coverage at or above project threshold (check coverage report)
  - Test files exist for all modules in scope

- [ ] 4.2 Integration tests
  **Agent:** tester
  **Scope:** API endpoints, data flow, component interactions.
  **Parallel:** yes
  **Parallel-with:** 4.1
  **Verify:**
  - Integration test suite passes with no failures
  - No skipped tests in the integration suite

- [ ] 4.3 E2E tests
  **Agent:** tester
  **Scope:** Critical user flows only. Happy path through key features.
  **Parallel:** yes
  **Parallel-with:** 4.1, 4.2
  **Verify:**
  - E2E suite passes
  - Covers all critical flows from the architecture plan

## Phase 5: Deployment

- [ ] 5.1 Containerization
  **Agent:** deployer
  **Scope:** Dockerfile(s), docker-compose.yml, .dockerignore, health checks.
  **Parallel:** yes
  **Parallel-with:** 4.x
  **Verify:**
  - `docker build` succeeds
  - `docker compose up` starts all services
  - Health checks return 200 for each service

- [ ] 5.2 CI/CD pipeline
  **Agent:** deployer
  **Scope:** CI config (GitHub Actions or equivalent). Build, test, lint, typecheck stages.
  **Parallel:** yes
  **Parallel-with:** 5.1
  **Verify:**
  - CI pipeline runs green on a push to the branch
  - All stages defined in config match project commands from AGENTS.md

## Phase 6: Documentation

- [ ] 6.1 README and developer docs
  **Agent:** documenter
  **Scope:** README.md with quick start. Development setup guide. Architecture overview.
  **Parallel:** yes
  **Parallel-with:** 5.x, 4.x
  **Verify:**
  - README quick-start commands are copy-pasteable and work when executed
  - All links in docs resolve (no 404s)
  - Architecture overview accurately reflects the codebase

## Exit Criteria

- [ ] All items above marked `[x]`
- [ ] `[PROJECT_TEST_COMMAND]` exits 0
- [ ] `[PROJECT_E2E_COMMAND]` exits 0 (if applicable)
- [ ] `[PROJECT_LINT_COMMAND]` exits 0
- [ ] `[PROJECT_TYPE_CHECK_COMMAND]` exits 0
- [ ] `git status` is clean (no uncommitted changes)
