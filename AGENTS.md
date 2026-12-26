# AGENTS.md

All AI coding agents (Codex, Claude Code, Antigravity, and other CLI/IDE agents) working in this repository MUST treat [CLAUDE.md](CLAUDE.md) as the shared project and collaboration standard.

## 1. Mandatory Startup & Task-Based Routing

At the start of every session—including non-code discussions—read [CLAUDE.md](CLAUDE.md) first, then load only the module guide required for the current task:

| Task Scope | Required Guide |
| --- | --- |
| Every session (architecture, DDD, commands, workspace protection) | [CLAUDE.md](CLAUDE.md) |
| Any change under `blog-web/` (UI, CSS, i18n, interaction, tests) | [blog-web/FRONTEND_GUIDE.md](blog-web/FRONTEND_GUIDE.md) |
| Packaging, CDN upload, production deployment, or live verification | [deploy/RELEASE_GUIDE.md](deploy/RELEASE_GUIDE.md) |
| Every session: local collaboration preferences (optional, local only) | `.private/AI-协作入口.md` (if present on disk; load its references by task) |

## 2. Four Non-Negotiable Agent Invariants

1. **Source-First Verification (Zero Hallucination)**: Inspect real files, line numbers, git status, and command outputs before making claims or edits. Never treat memory, old handoffs, or verbal assertions as proof of current code or test status.
2. **Dirty-Worktree & Concurrent-Edit Protection**: Run `git status --short --branch` before editing. Preserve all uncommitted local edits; never run destructive resets (`git reset --hard`, `git checkout -- .`, `git restore .`) without explicit user approval. If another session is actively modifying files during validation or packaging, stop and report instead of shipping a mixed snapshot.
3. **Deterministic Evidence Over Claims**: Backend/Go verification runs inside `blog-server/` (and `tools/project-link/` when touched); frontend runs inside `blog-web/`; formal releases MUST pass `deploy/build-release.ps1` + `deploy/release_gate.py`. Never bypass failing gates or overwrite failed evidence.
4. **Strict Write & Secret Boundaries**: Only `git commit`, `git push`, or deploy to production when explicitly requested by the user. Never stage or leak `config/config.*.yaml`, `.env`, `.private/`, tokens, or passwords.
