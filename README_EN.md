<div align="center">

# Yia Blog

**A personal blog and AI workspace**

![Go](https://img.shields.io/badge/Go-1.25-00ADD8?logo=go&logoColor=white)
![React](https://img.shields.io/badge/React-19-149ECA?logo=react&logoColor=white)
![TypeScript](https://img.shields.io/badge/TypeScript-3178C6?logo=typescript&logoColor=white)
![License](https://img.shields.io/badge/License-MIT-green)

[Live demo](https://sryia.cn/) · [Frontend](https://github.com/Yia-Ovo/yia-blog/tree/main/blog-web) · [Backend](https://github.com/Yia-Ovo/yia-blog/tree/main/blog-server)

[简体中文](README.md) · **English**

</div>

---

Yia Blog combines a Go backend with a React interface for articles, original serial fiction, and a personal AI workspace. It brings writing, project conversations, context-aware Q&A, and technology discovery into one place, with daily artwork and four interface languages.

## ✨ Features

- **Articles and fiction**: Publish articles, browse categories, read serial chapters, and join moderated comments with concurrency-safe likes (transaction + row lock + unique constraint). Edits to approved comments return them to review.
- **Writing and draft protection**: Import Markdown, upload or paste images, preview draft images, and recover browser drafts with account-specific storage and unsaved-work warnings.
- **Dual JWT auth and role governance**: Separate user and administrator JWT authentication backed by Redis online tokens, blacklists, `token_version`, and fail-closed middleware checks, plus tiered administrator role governance with `system_ownership` and `admin_role_audit`.
- **AI workspace**: Authorized administrators can switch across configured default, CC, and Neon model channels while preserving chat history, attach text/image/PDF files, fork frozen conversation snapshots, and query controlled project knowledge.
- **AI and GitHub discovery**: Browse model updates, tools, tutorials, and active repositories with topic/source filters, project statistics, and original links. Scheduled refreshes retain existing content when a source is unavailable.
- **Weather and daily quotations**: Check city weather, refresh it, or choose another quotation with attribution. Local quotations remain available while the optional live service loads or is unavailable.
- **Performance, CDN, and four languages**: Daily artwork rotates by Beijing calendar date with distinct light/dark themes, Cloudflare Pages static CDN delivery, first-screen asset optimization, and Chinese/English/Japanese/Vietnamese UI switching that preserves ongoing input.
- **Controlled release gate and CI**: Unified packaging and verification pipeline (`deploy/build-release.ps1` + `deploy/release_gate.py`) tying source, Vitest proofs, fixed 8-hex-hash CDN origins, and SHA manifests together, backed by GitHub Actions CI.

## 📷 Preview

These existing public-page screenshots illustrate the UI; see the live site for its current appearance.

**Home**

![Home](blog-web/readme-assets/home.png)

<details>
<summary>Article reading and dashboard</summary>

![Article reading](blog-web/readme-assets/article.png)
![Dashboard](blog-web/readme-assets/dashboard.png)

</details>

## 🌐 Try it online

- [Browse articles](https://sryia.cn/) without signing in.
- [Read serial fiction](https://sryia.cn/novels) with chapter navigation.
- [Explore AI news and GitHub projects](https://sryia.cn/news).
- [Create an account](https://sryia.cn/register) to use personal writing features.
- [Dashboard](https://sryia.cn/dashboard): view announcements. FAQ and service monitoring are still placeholders.

Administrator and [AI workspace](https://sryia.cn/admin/ai) access require authorization; no public administrator account is provided. Draft recovery and the novel's last-opened chapter are local to the current browser. Screenshots and committed source may include changes that have not reached the live deployment.

## Using the AI workspace

Web AI requires an enabled provider, a server-side API key, and an allowed administrator account. Private project materials, configured shared conversations, and computer pairing require a current super-administrator account listed in `private_knowledge_admin_ids`. Available models and quotas come from the backend configuration.

Computer continuation requires Windows, Python, a working Codex CLI, a checkout of this project, and access to the same website. The owner administrator generates a single-use pairing code in the AI workspace, then runs the [bridge installer](https://github.com/Yia-Ovo/yia-blog/blob/main/blog-server/tools/codex-sync/install-bridge.ps1) with the appropriate server, project, and Python paths. Enter the code at the terminal prompt; the installed bridge starts after Windows sign-in.

The web can read already-synchronized, unarchived history while the computer is offline. Supported requests with files can wait for the computer to reconnect; offline API answers do not perform computer-side work and are not replayed on the computer after reconnection. Reinstalling the bridge initiates a new pairing. Archived chats leave the active directory while saved history remains available on disk. Repository code, private project materials, and website history require separate configuration and maintenance.

## 🧩 Architecture

```mermaid
flowchart LR
    Web[React + TypeScript] --> Handler[Gin Handler]
    Handler --> App[App Service]
    App --> Domain[Domain Service]
    Domain --> Repo[Repository interface]
    Infra[Infrastructure repositories] -. implements .-> Repo
    Infra --> MySQL[(MySQL)]
    Infra --> Files[(JSON files)]
    Infra --> HTTP[Model and quote APIs]
    App --> Cache[Redis repository]
    Cache --> Redis[(Redis)]
```

Handlers process HTTP; application services coordinate use cases and caching; domain services enforce permissions, ownership, and state rules; infrastructure repositories read and write data. Redis manages caches and login state. User and administrator JWT authentication remain separate, and the server enforces resource permissions.

MySQL stores core blog tables and role-governance audit tables (`system_ownership`, `admin_role_audit`) via manual SQL migrations (no AutoMigrate). AI state, imported histories, task queues, and news snapshots use controlled JSON file repositories with atomic writes. Public static assets and daily artwork support export to immutable Cloudflare Pages CDN deployments. The optional Python quote service collects and stores quotations and serves them to the Go backend.

## Frontend technologies

- **Framework**: React 19, TypeScript
- **Build tool**: Vite
- **Routing**: React Router
- **Content rendering**: Markdown and DOMPurify sanitization
- **Interaction**: Request cancellation, stale-response protection, local draft recovery, accessible menus, and viewport-aware AI/login layouts

## Backend technologies

- **Language and framework**: Go, Gin
- **Storage**: MySQL, GORM
- **Cache and login state**: Redis
- **Configuration and logging**: Local YAML through `goccy/go-yaml`, Zap
- **Architecture**: DDD layers, Handler → App → Domain → Repo

The optional quote service uses Python, FastAPI, HTTPX, and JSON file storage. Local YAML is the normal documented startup path; apply configuration changes with a service restart.

## Source code

- **Frontend**: [blog-web](https://github.com/Yia-Ovo/yia-blog/tree/main/blog-web)
- **Backend**: [blog-server](https://github.com/Yia-Ovo/yia-blog/tree/main/blog-server)
- **Quote service**: [quote-service](quote-service/)

## Repository layout

```text
blog-server/       Backend, DDD layers, tests, configuration example, and manual SQL migrations
blog-web/          Frontend, tests, CDN export scripts, and build configuration
deploy/            Controlled release scripts, release gate checks, release guide, and tests
quote-service/     Optional Python quotation service and its tests
.gitignore         Git ignore rules
README.md          Chinese introduction
README_EN.md       English introduction
LICENSE            MIT license
CONTRIBUTING.md     Contribution guidelines
SECURITY.md         Security reporting policy
```

The repository excludes real configuration, business databases, runtime AI/quotation data, private technical notes, article manuscripts, and novel manuscripts.

## Local development

The backend requires Go 1.25.3+, MySQL, and Redis; the frontend requires Node.js 22.12+. Python 3.11+ is needed only for the optional live quote service.

Copy [config.example.yaml](blog-server/config/config.example.yaml) to `config.dev.yaml` in the same directory. Fill in your database, Redis, separate JWT secrets, allowed frontend origins, and local storage paths. Adjust AI `data_dir`, `knowledge_dir`, and `workspace_dir` for your machine before enabling those features. `APP_ENV` defaults to `dev`, and `-c` selects a configuration file.

Create the database and follow the [migration instructions](blog-server/migrations/README.md): a new empty database uses the initial schema; an existing database needs only its unapplied migrations after backup. Startup does not run GORM AutoMigrate or create a public administrator account.

```bash
# Terminal 1: start the backend
cd blog-server
go run . -c config/config.dev.yaml
```

```bash
# Terminal 2: start the frontend
cd blog-web
npm ci --ignore-scripts
npm run dev
```

Open [http://127.0.0.1:5173](http://127.0.0.1:5173). The development proxy forwards `/api` to the Go backend at `127.0.0.1:8081`; see [frontend setup](blog-web/README.md) for API and CORS configuration.

### Optional live quote service

The quote service defaults to `127.0.0.1:8090`. For Linux/macOS, use a separate terminal:

```bash
cd quote-service
python3 -m venv .venv
source .venv/bin/activate
python -m pip install -r requirements.prod.txt
python -m app.main
```

Windows activation and additional settings are in the [quote-service guide](quote-service/README.md). Enable the Go `quote` configuration and match its `base_url` to the service; set `quote.enabled: false` when not running it. Keep the service on loopback or a private network. For internal authentication, configure the same token in `QUOTE_INTERNAL_TOKEN` and the Go backend's `YIA_QUOTE_INTERNAL_TOKEN`.

AI keys belong in backend environment variables such as `YIA_AI_API_KEY`, `YIA_GEMINI_API_KEY`, and, when enabling an execution worker, `YIA_AI_WORKER_KEY`. Never put service keys in frontend `VITE_*` variables, screenshots, or committed configuration. Private knowledge and execution features are opt-in; keep runtime data out of Git and use HTTPS for public login and AI requests.

## Verification

Run backend checks from `blog-server/`:

```bash
go test ./...
go vet ./...
go build .
```

Run frontend checks from `blog-web/`:

```bash
npm test
npm run build
```

For quote-service development, install `requirements.txt` and run `pytest` from `quote-service/`. Controlled release and CDN verification procedures are documented in [deploy/RELEASE_GUIDE.md](deploy/RELEASE_GUIDE.md). Functional tests and builds are separate from browser/real-device checks and deployment.

## AI-Assisted Development

AI coding tools, including Codex, played a significant role in building Yia Blog.

- **Backend**: AI-assisted implementation of parts of the codebase.
- **Frontend**: Primarily developed with AI coding tools.
- **Testing and deployment**: Completed with AI assistance.

I was responsible for project planning, requirements, and technical direction, and also participated in backend development.

## License

Code is licensed under the [MIT License](LICENSE). Third-party images, personal works, and uploaded site content have separate rights.

## 🤝 Community and contributions

Ideas, feedback, and contributions are welcome.

If you find a bug or have a feature suggestion, open an Issue. To improve code or documentation, submit a Pull Request.

Please read the [contribution guidelines](CONTRIBUTING.md) before contributing. Thank you for your feedback and support! Report security issues according to [SECURITY.md](SECURITY.md).
