# AGENTS.md — Project Conventions

This file is read by every dispatched agent (architect, designer, implementer, tester,
deployer, documenter, reviewer). Keep it current — stale conventions are worse than none.

## Tech Stack

[Describe: language, framework, database, packages, platform targets.]

## Project Commands

| Command | What it does |
|---------|-------------|
| `[PROJECT_TEST_COMMAND]` | Run the test suite |
| `[PROJECT_LINT_COMMAND]` | Run the linter |
| `[PROJECT_TYPE_CHECK_COMMAND]` | Run the type checker |
| `[PROJECT_BUILD_COMMAND]` | Production build |
| `[PROJECT_E2E_COMMAND]` | End-to-end tests (optional) |

## Directory Structure

```
src/
  components/   — UI components
  lib/          — utilities, helpers
  pages/        — route/page components
  styles/       — global styles, design tokens
docs/
  architecture/ — ADRs, API specs, data model
tests/
```

## Code Conventions

- [Add project-specific rules: naming, imports, file organization, etc.]

## Testing

- Framework: [vitest / jest / pytest / etc.]
- Test files: `*.test.ts` or `*.spec.ts`
- Run with: `[PROJECT_TEST_COMMAND]`

## Linting & Formatting

- Linter: [eslint / biome / ruff / etc.]
- Formatter: [prettier / biome / etc.]
- Run with: `[PROJECT_LINT_COMMAND]`

## Git Conventions

- Branch naming: [feature/xxx, fix/xxx, etc.]
- Commit style: [conventional commits, squash, etc.]
