## Context & Circumstances (Why)
<!-- What problem, incident, constraint, or issue motivated this change? Link related issue/PR if applicable. -->

## What Changed
<!-- Concise bullets describing the behavioral or structural changes. -->
- 

## Trade-offs & Decisions
<!-- Alternatives considered, rejected approaches, risks, or link to an ADR in docs/adr/. -->

## Verification
<!-- Exact commands run and observed result (e.g., go test -v -race ./..., npm run build, mobile 375px check). -->

## Type of Change
- [ ] Bug fix
- [ ] New feature
- [ ] UI / Mobile UX improvement
- [ ] Documentation

## Checklist
- [ ] `cd backend-go && go test -v -race ./...` passes
- [ ] `cd frontend && npm run build` compiled `backend-go/internal/web/static/dist/` cleanly
- [ ] Zero Unicode emojis added to UI components (used `Icon.svelte`)
- [ ] Tested on mobile viewport without horizontal overflow
- [ ] No `.env`, SSH keys, or `.db` files included
- [ ] Added/updated an ADR in `docs/adr/` if this introduces or changes an architectural decision (and updated `docs/INDEX.md` if new docs were added)
