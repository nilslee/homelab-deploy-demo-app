# demo-app

A small full-stack task list, used to test the homelab app deployment path:
`release.yaml` → Zot → `homelab-deploy` (`main` → `gate.yaml` → `deployed`) → Argo CD → Crossplane → k3s.

- **Backend:** Go 1.27, `net/http`, [pgx v5](https://github.com/jackc/pgx), embedded SQL migrations
- **Frontend:** server-rendered HTML with [templ](https://templ.guide), plain CSS, no JavaScript
- **Database:** PostgreSQL 17 (CloudNativePG on the homelab, `compose.yaml` locally)

The page shows the release version, the commit and the schema version in the footer, and the
environment in the header. So you can see at a glance which release an environment runs.

## What the app owns

Like every app on the platform, this repo owns four things only:

| Concern | File |
|---|---|
| Quality | `.github/workflows/pr.yaml` (the Go job, then the shared checks) |
| Image | `Dockerfile` |
| Declaration (what the app is and needs) | `score.yaml` |
| Publishing | `.github/workflows/release.yaml` (a short caller of the shared release logic) |

**Not here:** Kubernetes YAML, hostnames per environment, replicas, sizes, which version runs
where, and secret values. The private platform repo `homelab-deploy` holds the environments,
and the secret store holds the values. This repo is public, so it names no internal host,
address or secret path. CI checks that on every run.

## Layout

| Path | Contains |
|---|---|
| `cmd/server/` | `main`: config, Postgres connect with retry, migrations, HTTP server, graceful shutdown |
| `internal/config/` | Settings from environment variables |
| `internal/db/` | Connection pool, migration runner with an advisory lock |
| `internal/db/migrations/` | Forward-only SQL migrations, `NNNN_name.sql`, embedded in the binary |
| `internal/store/` | Data access for the `tasks` table |
| `internal/web/` | Routes, HTML handlers, JSON API, middleware, embedded static files |
| `internal/web/views/` | templ components (`*.templ`) and the generated `*_templ.go` (committed) |
| `score.yaml` | Score declaration: container, probes, `postgres`, `secret` and `route` resources |
| `compose.yaml` | Local Postgres and app |
| `.trivyignore` | Accepted CVEs, each with a reason and a review date (empty) |

## Run locally

Requirements: Go 1.27 (or any Go that can download the toolchain in `go.mod`) and Docker.
templ is a Go tool dependency (`go tool templ`), so you do not install it separately.

```bash
make run        # Postgres in Docker, the server with go run on http://localhost:8080
make watch      # the same, with live reload of the templ views (proxy on :7331)
make up         # the app image and Postgres, both in docker compose
make test       # unit tests
make test-db    # unit and integration tests on the compose Postgres
make help       # all targets
```

After a change to a `.templ` file, run `make generate` and commit the `*_templ.go` files.
`pr.yaml` fails if they are stale.

## Configuration

| Variable | Default | Source on the homelab |
|---|---|---|
| `DATABASE_URL` | (required) | Secret `demo-app-db-connection`, key `uri` (resource `db`) |
| `API_TOKEN` | empty: API writes off | Secret `demo-app-api-token-connection`, key `value` (resource `api-token`) |
| `APP_ENV` | `development` | `score.yaml`, overridden per environment |
| `LOG_LEVEL` | `info` | `score.yaml`, overridden per environment |
| `PUBLIC_BASE_URL` | empty | `score.yaml`, overridden per environment |
| `PORT` | `8080` | not set: the probes and the Service use 8080 |

Logs are JSON on stdout, one line for each request. The probes log at `debug` only.

## Endpoints

| Method and path | Auth | Purpose |
|---|---|---|
| `GET /` | none | Task list (HTML) |
| `POST /tasks`, `POST /tasks/{id}/toggle`, `POST /tasks/{id}/delete` | same-origin forms | UI actions |
| `GET /healthz` | none | Liveness: the process runs. Does not touch the database |
| `GET /readyz` | none | Readiness: Postgres answers a ping within 2 s |
| `GET /api/info` | none | `app`, `version`, `commit`, `env`, `schema_version`, `api_writes_enabled` |
| `GET /api/tasks` | none | All tasks as JSON |
| `POST /api/tasks` `{"title": "…"}` | Bearer `API_TOKEN` | Create a task |
| `PATCH /api/tasks/{id}` `{"done": true}` | Bearer `API_TOKEN` | Mark done or open |
| `DELETE /api/tasks/{id}` | Bearer `API_TOKEN` | Delete a task |

```bash
BASE_URL=http://localhost:8080     # or the URL of an environment
curl -s "$BASE_URL/api/info"
curl -s -X POST -H "Authorization: Bearer $API_TOKEN" -d '{"title":"from curl"}' \
  "$BASE_URL/api/tasks"
```

The forms are protected against CSRF by Go's `http.CrossOriginProtection`
(`Sec-Fetch-Site` and `Origin` headers). Each response has a strict Content-Security-Policy.

## Database migrations

Migrations run when the app starts, before it listens:

1. The app takes the session advisory lock **`28259018365562992`** (`0x64656d6f617070`,
   "demoapp" in ASCII) with `pg_advisory_lock`. Other replicas wait for it.
2. It applies each file in `internal/db/migrations/` that is not in `schema_migrations`,
   one transaction per file.
3. It releases the lock. Then the next replica takes it and finds nothing to do.

Rules, because old and new pods run at the same time during a rollout and after a rollback:

- **Backward compatible only:** expand, then migrate, then contract, over separate releases.
  For example, add a nullable column first. Drop the old column only when no release uses it.
- **Never edit** a migration that a release shipped. Add a new file with the next number.
- A database that is **ahead** of the binary (after a rollback) is accepted with a warning.

To see the lock while a pod migrates:

```sql
SELECT pid, granted FROM pg_locks
 WHERE locktype = 'advisory' AND classid = 6579565 AND objid = 1868656752;
```

(For a `bigint` key, `classid` holds the high 32 bits and `objid` the low 32 bits.)

## CI

Both workflows are short **callers**. The logic is in the private platform repo
`homelab-deploy`, as the composite actions `ci/pr` and `ci/release`. A public repo cannot
call an action or a reusable workflow of a private repo, so each run does this first:

1. It gets a read-only `nilslee-release-bot` token for `homelab-deploy`.
2. It checks out this repo into `app/` and the signed branch `deployed` of `homelab-deploy`
   into `.platform/`.
3. It verifies the signature of `.platform/` against the gate key (the variables
   `GATE_PUBLIC_KEY` and `GATE_SIGNING_KEY_FPR`). It stops if the signature is not good.
4. It runs `./.platform/ci/pr` or `./.platform/ci/release`. `app/` is the only build context.

So a change to the shared logic is reviewed and signed in `homelab-deploy`, and this repo
uses it from its next run on.

**`pr.yaml`** on each pull request:

- `go`: `go mod verify`, generated templ code is committed, `go vet`, golangci-lint,
  `go test -race` with a Postgres 17 service (the integration tests run there).
- `checks` (`ci/pr`): the public repo check, an image build without push, and `score-k8s`
  with the platform provisioners, then a schema check that also checks the `params` of each
  resource. Skipped on PRs from forks, because they get no secrets.

**`release.yaml`** on each merge to `main` (or by hand, with a `patch`, `minor` or `major` bump),
through `ci/release`:

1. The public repo check, then the next version from the latest `v*` tag. A version is
   never reused.
2. The image build, with `VERSION` baked into the binary, then a Trivy scan **before** any
   push. It stops on a `CRITICAL` CVE that has a fix, unless `.trivyignore` accepts it.
3. The image `apps/demo-app:<version>`, then the deploy artifact `deploy/demo-app:<version>`,
   then the git tag `v<version>`.
4. `nilslee-release-bot` sets the staging version in `homelab-deploy`. The platform's gate
   signs that change, and Argo CD deploys it. The first release of an app only publishes:
   then the staging folder is added in `homelab-deploy` by hand.

All actions are pinned by commit SHA. Dependabot keeps the actions, the Go modules and the
base images up to date (`.github/dependabot.yml`).

### Onboarding

`scripts/app-onboard.sh` in the Homelab repo creates the registry push account of this app
(`ci-push-demo-app`, which can push only `apps/demo-app` and `deploy/demo-app`) and sets
these values without showing them:

| Kind | Name |
|---|---|
| Variable | `RELEASE_BOT_APP_ID`, `GATE_PUBLIC_KEY`, `GATE_SIGNING_KEY_FPR` |
| Secret | `RELEASE_BOT_PRIVATE_KEY` (also as a Dependabot secret) |
| Secret | `ZOT_PUSH_PASSWORD` (account `ci-push-demo-app`) |
| Secret | `ZOT_READ_PASSWORD` (account `ci-read`, also as a Dependabot secret) |
