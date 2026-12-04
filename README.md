# StreamiX

StreamiX is a distributed media processing platform built to explore the engineering behind large-scale video infrastructure. Users upload videos, a background worker transcodes them into adaptive streaming formats (HLS), and a dashboard tracks every job through its lifecycle.

The project is a learning-oriented implementation of the systems that power modern media platforms: asynchronous job processing, object storage, distributed workers, realtime updates, and secure authentication. It is written as production-grade Go services with a Next.js frontend, and every layer is kept small enough to read end to end.

## High Level Architecture

StreamiX follows an asynchronous event-driven architecture where the API coordinates uploads, Redis queues transcoding jobs, Go workers process videos with FFmpeg, and object storage holds both raw uploads and HLS artifacts. The local filesystem is the default; S3-compatible buckets are supported as an alternative.

![StreamiX High Level Architecture](./public/streamix-architecture.png)

## Features

### Current

**Authentication**
- Email/password registration with bcrypt password hashing
- JWT access and refresh tokens (HS256)
- Protected API routes via Bearer token middleware
- Ownership checks on all user-scoped resources

**Video upload**
- Multipart uploads up to 2 GB (MP4, WebM, MOV)
- Direct-to-storage uploads through a pluggable `Storage` interface with local filesystem and S3-compatible drivers
- Immediate database record creation with rollback of orphaned objects on failure

**Transcoding pipeline**
- Job queue backed by Redis Streams with consumer groups
- At-least-once delivery: failed jobs stay pending and are reclaimed by workers for retry (`XAUTOCLAIM`) inside a bounded window, then land in a terminal failure state
- FFprobe metadata extraction (duration, resolution)
- HLS transcoding into multiple renditions (1080p/720p/480p, falling back to 240p for low-resolution sources)
- Master playlist generation with proper bandwidth metadata
- Thumbnail extraction
- Outputs written to storage alongside the source object

**Playback**
- Short-lived, video-scoped signed playback URLs for native HLS players and plain media requests
- Playback tokens authorize HLS playlists, segments, and thumbnails without per-request Authorization headers

**Processing lifecycle**
- Videos transition through `uploaded → queued → processing → completed | failed`
- Status endpoint for polling, with 5-second polling built into the frontend

**Web application**
- Landing page with product sections
- Login and signup with client-side validation (react-hook-form + zod)
- Dashboard with video library, upload flow with progress bar, and per-video detail pages
- Protected route groups that redirect unauthenticated users

**Engineering foundations**
- Structured logging (`log/slog`), request IDs, recovery middleware, CORS
- Standard response envelopes for success and error payloads
- Unit tests for storage, video service, queue, and transcoder packages
- Docker Compose development stack for PostgreSQL, Redis, API, worker, and web

### Not yet implemented

The following are tracked in the roadmap and intentionally absent from this version:

- Realtime status updates (the dashboard currently polls every 5 seconds)
- Kubernetes manifests and CI/CD deployment automation
- Request, worker, and queue observability metrics

## Architecture

```text
Client
   │
   ▼
Frontend (Next.js)          ── polls status every 5s
   │
   ▼
API Service (Go/Gin)
   ├── PostgreSQL            users, videos
   ├── Redis Streams         video-transcode queue
   └── Object Storage        source files, HLS segments, thumbnails
            │
            ▼
        Worker Service       consumes jobs, runs FFmpeg
            │
            ▼
            FFmpeg           HLS renditions + thumbnail
```

### Frontend

A Next.js App Router application with three route groups:

- `(marketing)` — the public landing page and docs page
- `(auth)` — guest-only login and signup; authenticated users are redirected to the dashboard
- `(authentication)/(dashboard)` — the protected dashboard: overview, upload, video library, and video detail pages. Unauthenticated users are sent to `/login?next=...` and returned to their original page after signing in.

Server state is managed with TanStack Query; authentication state lives in a React context backed by localStorage and an axios request interceptor that attaches the Bearer token. Forms use react-hook-form with zod validation, uploads use react-dropzone, and video status is polled every five seconds. Completed videos request a short-lived playback session and use the returned signed HLS URL with hls.js, falling back to native HLS playback where hls.js is unavailable (for example iOS Safari). The token in the URL path also authorizes variant playlists, segments, and the poster without attaching an Authorization header. The player refreshes an expired session once, resumes at the previous position, and displays loading, buffering, and playback-error states.

### Backend

The API is a layered Gin application. `bootstrap` wires configuration, database, storage, and the queue into a dependency container, and `routes` registers handlers. Handlers parse requests and map errors to the standard envelope; services hold business logic (ownership checks, status transitions); repositories are thin GORM wrappers. Interfaces are defined at the point of use (service → repository, service → storage, service → queue), which keeps the core testable with mocks.

### Authentication

Registration hashes passwords with bcrypt and stores the hash. Login verifies the password and issues two signed JWTs: a short-lived access token (15 minutes by default) carried as `Authorization: Bearer <token>`, and a longer-lived refresh token. The `Auth` middleware validates the access token and injects the user ID into the request context; every video route derives the acting user from the token, never from the request body.

Signed playback tokens are separate HS256 JWTs with `type=playback`, a user ID, and a video ID. They expire after `PLAYBACK_TOKEN_TTL` (one hour by default), cannot authenticate API routes, and are only accepted by the public playback routes.

### Storage

The `internal/storage` package defines a minimal interface (`Save`, `Open`, `Delete`) and ships local-filesystem and S3-compatible implementations. `Open` returns a streaming object handle with optional size, content type, and modification time metadata, so the API can set `Content-Length`, answer local `Range` requests, and close the object when the client disconnects without buffering media in memory. Set `STORAGE_DRIVER=local` (the default) or `STORAGE_DRIVER=s3` and configure the `S3_*` variables. Object keys are identical across drivers and namespaced per user and video:

```text
storage/{user_id}/{video_id}/{original_filename}   source file
storage/{user_id}/{video_id}/hls/master.m3u8       master playlist
storage/{user_id}/{video_id}/hls/{rendition}/...   variant playlists + segments
storage/{user_id}/{video_id}/thumbnail.jpg         poster frame
```

Both the API and worker select the same driver from configuration, so uploads, transcoding reads, HLS outputs, and signed playback all use the configured backend.

### Upload pipeline

1. The client uploads the file as `multipart/form-data` to `POST /api/v1/videos`.
2. The API stores the object, creates the video record, and publishes a job (`{video_id, user_id, storage_key, filename}`) to the `video-transcode` Redis Stream.
3. The worker consumes the job, marks the video `processing`, downloads the source, probes it, and transcodes into HLS renditions plus a thumbnail.
4. Outputs are written back to storage under the `hls/` prefix.
5. The video is marked `completed`; failures are marked `failed`, while transient errors leave the message pending for the queue to reclaim and retry.

The API and worker are independent processes that only share the database, storage, and queue — the worker can be scaled horizontally, with consumer groups distributing jobs across instances.

## Technology Stack

### Frontend

| Area | Choice |
|---|---|
| Framework | Next.js 16 (App Router), React 19, TypeScript |
| Styling | Tailwind CSS v4, shadcn-style primitives built on radix slots |
| Server state | TanStack Query |
| Video playback | hls.js |
| Forms | react-hook-form + zod |
| Uploads | react-dropzone |
| Auth state | React context + axios interceptors |
| Animation | framer-motion |
| Notifications | sonner |
| Icons | lucide-react |

### Backend

| Area | Choice |
|---|---|
| Language | Go 1.25 |
| HTTP | Gin |
| Database access | GORM (PostgreSQL driver) |
| Job queue | Redis Streams (`go-redis`) |
| Auth | `golang-jwt/jwt/v5`, `golang.org/x/crypto/bcrypt` |
| Video tooling | system FFmpeg / FFprobe binaries |
| Logging | `log/slog` |
| Config | environment variables via `godotenv` |

### Tooling

- pnpm for the frontend workspace
- SQL migrations maintained under `migrations/` for reference; the API also auto-migrates the schema on startup with GORM `AutoMigrate`
- Go unit tests for the core packages (`go test ./...`)

## Repository Structure

```text
apps/
  api/
    cmd/api/                  API binary entrypoint
    internal/
      bootstrap/              wires config, db, storage, queue, routes
      container/              dependency container (DI)
      routes/                 HTTP route registration
    worker/
      cmd/worker/             worker binary entrypoint (consume loop)
      internal/processor/     per-job pipeline: download, transcode, upload, status
internal/
  auth/                       JWT token manager and claims
  config/                     env-driven configuration with defaults
  database/                   PostgreSQL connection + schema migration
  http/                       standard response/error envelope helpers
  logger/                     slog setup
  middleware/                 request ID, recovery, logging, CORS, auth
  queue/                      Redis Streams producer/consumer with retry
  storage/                    storage abstraction + local and S3 drivers
  transcoder/                 ffprobe/FFmpeg wrapper: HLS renditions, thumbnails
  users/                      user model, repository, service, handler
  videos/                     video model, repository, service, handler, job types
migrations/                   SQL schema migrations (reference)
apps/web/                     Next.js application
  app/                        route groups: marketing, auth, dashboard
  components/                 ui, dashboard, auth, landing-page primitives
  hooks/                      TanStack Query hooks (auth, profile, videos)
  lib/                        api client, environment config, utilities
  providers/                  auth, query-client, theme providers
  services/                   typed API service wrappers
  types/                      shared API types
  validations/                zod schemas
```

Key packages are deliberately scoped: `internal/queue` knows nothing about videos, `internal/transcoder` knows nothing about storage, and `internal/videos` depends only on narrow interfaces it defines itself. This keeps the worker reusable and the packages independently testable.

## Local Development

### Docker Compose

The fastest way to run the full stack is Docker Compose. It starts PostgreSQL, Redis, the API, the transcoding worker with FFmpeg, and the production Next.js build:

```bash
docker compose up --build
```

Open `http://localhost:3000`; the API is available at `http://localhost:8080`. PostgreSQL and Redis stay on the internal Compose network and are not published to the host.

If port `3000` or `8080` is already in use, override the published ports:

```bash
WEB_PORT=3001 API_PORT=8081 docker compose up --build
```

The web image is built with the API URL baked in, and the API CORS origin follows `WEB_PORT`, so use `--build` whenever either port changes. `PUBLIC_HOST` can be set when the stack is accessed through a hostname other than `localhost`. On memory-constrained Docker hosts, add `--parallel 1` to limit concurrent image builds.

To run the stack against a local MinIO bucket instead of the filesystem:

```bash
docker compose -f compose.yaml -f compose.s3.yaml up -d --build
```

This starts MinIO on `http://localhost:9000` (console at `http://localhost:9001`), creates the `streamix` bucket, and configures the API and worker to use it. Override `S3_BUCKET`, `S3_ACCESS_KEY_ID`, or `S3_SECRET_ACCESS_KEY` when needed. Existing local-filesystem videos are not migrated when switching drivers.

The compose stack reads `JWT_SECRET`, `DB_USER`, `DB_PASSWORD`, and `DB_NAME` from the shell or the root `.env` file. Development defaults are provided for all four; change `JWT_SECRET` before exposing the stack beyond your machine. `PLAYBACK_TOKEN_TTL` defaults to `1h`.

Useful commands:

```bash
docker compose logs -f api worker    # follow backend logs
docker compose exec postgres psql -U streamix -d streamix
docker compose exec redis redis-cli
docker compose down                  # stop the stack
docker compose down -v               # stop and delete database, Redis, and storage volumes
```

If you use Docker Compose, you can skip the manual setup below.

### Prerequisites

- Go 1.25+
- PostgreSQL (running locally)
- Redis 7+ (or a compatible server such as Valkey)
- FFmpeg and FFprobe on `PATH` (required by the worker)
- Node.js 20+ and pnpm

### Setup

```bash
git clone https://github.com/shivamx64/streamix.git
cd streamix

# Backend dependencies
go mod download

# Frontend dependencies
cd apps/web
pnpm install
cd ../..
```

### Environment

Copy the required values into `.env` at the repository root (see the environment variables table below). The API, worker, and any direct Go invocations load this file automatically. At minimum, set the database connection and `JWT_SECRET`:

```bash
DB_HOST=localhost
DB_PORT=5432
DB_USER=postgres
DB_PASSWORD=postgres
DB_NAME=streamix
JWT_SECRET=change-me
```

### Database

Create the database:

```bash
createdb streamix
```

The API auto-migrates the schema on startup via GORM. For a fresh install with the SQL migrations instead:

```bash
psql -d streamix -f migrations/001_create_users_table.sql
psql -d streamix -f migrations/002_create_videos_table.sql
```

### Running the backend

```bash
go run ./apps/api/cmd/api
```

The API listens on `http://localhost:8080` and answers `GET /health`.

### Running the worker

```bash
go run ./apps/api/worker/cmd/worker
```

Start Redis first (`redis-server`), or the worker exits on startup. With both processes running, uploads flow through the full pipeline automatically.

### Running the frontend

```bash
cd apps/web
pnpm dev
```

The app is served at `http://localhost:3000` and expects the API at `http://localhost:8080/api/v1` (override with `NEXT_PUBLIC_API_BASE_URL`).

### Tests

```bash
go test ./...
```

Transcoder tests generate real media with FFmpeg and are skipped when the binaries are unavailable.

## Environment Variables

| Variable | Required | Default | Description |
|---|---|---|---|
| `APP_NAME` | no | `streamix-api` | Application name used in logs |
| `APP_ENV` | no | `development` | Runtime environment; switches log format to JSON in production |
| `APP_VERSION` | no | `dev` | Version reported by the health endpoint |
| `HTTP_HOST` | no | `0.0.0.0` | API bind address |
| `HTTP_PORT` | no | `8080` | API bind port |
| `CORS_ALLOWED_ORIGINS` | no | `http://localhost:3000` | Comma-separated browser origins allowed to call the API |
| `DB_HOST` | yes | — | PostgreSQL host |
| `DB_PORT` | yes | — | PostgreSQL port |
| `DB_USER` | yes | — | PostgreSQL user |
| `DB_PASSWORD` | yes | — | PostgreSQL password |
| `DB_NAME` | yes | — | PostgreSQL database name |
| `DB_SSLMODE` | no | `disable` | PostgreSQL SSL mode |
| `JWT_SECRET` | yes | — | Secret used to sign and verify JWTs |
| `JWT_ACCESS_TOKEN_TTL` | no | `15m` | Access token lifetime (Go duration) |
| `JWT_REFRESH_TOKEN_TTL` | no | `168h` | Refresh token lifetime (Go duration) |
| `PLAYBACK_TOKEN_TTL` | no | `1h` | Signed playback URL lifetime (Go duration) |
| `STORAGE_DRIVER` | no | `local` | Storage backend (`local` or `s3`) |
| `LOCAL_STORAGE_ROOT` | no | `storage` | Root directory for local storage |
| `S3_ENDPOINT` | no | — | Custom S3-compatible endpoint, for example `minio:9000`; leave empty for AWS |
| `S3_REGION` | no | `us-east-1` | S3 region |
| `S3_BUCKET` | when `STORAGE_DRIVER=s3` | — | Bucket for sources, HLS outputs, and thumbnails |
| `S3_ACCESS_KEY_ID` | no | — | Static S3 access key; omit to use the default AWS credential chain |
| `S3_SECRET_ACCESS_KEY` | no | — | Static S3 secret key |
| `S3_USE_SSL` | no | `true` | Use HTTPS for a custom endpoint |
| `S3_FORCE_PATH_STYLE` | no | `false` | Use path-style addressing; required by many MinIO setups |
| `QUEUE_DRIVER` | no | `redis` | Job queue backend (only `redis` is implemented) |
| `REDIS_ADDR` | no | `localhost:6379` | Redis address |
| `REDIS_PASSWORD` | no | — | Redis password |
| `REDIS_DB` | no | `0` | Redis logical database |
| `QUEUE_STREAM` | no | `video-transcode` | Redis Stream used for transcode jobs |
| `QUEUE_GROUP` | no | `transcode-workers` | Consumer group name |
| `QUEUE_CLAIM_IDLE` | no | `3s` | How long a failed job waits before a worker reclaims it |
| `NEXT_PUBLIC_API_BASE_URL` | no | `http://localhost:8080/api/v1` | API base URL used by the web client |

## API

All endpoints except `/health`, `/auth/register`, and `/auth/login` require `Authorization: Bearer <access_token>`.

Every response uses one of two envelopes:

```json
{ "success": true, "message": "...", "data": { } }
```

```json
{ "success": false, "error": { "code": "NOT_FOUND", "message": "..." } }
```

### Health

`GET /health` — public.

```json
{
  "success": true,
  "message": "Service is healthy",
  "data": { "status": "healthy", "environment": "development", "version": "dev" }
}
```

### Auth

#### Register

`POST /api/v1/auth/register` — public.

Body:

```json
{ "email": "user@example.com", "password": "password123" }
```

`password` must be at least 8 characters. Responds `201` with the created user (no tokens — register then login):

```json
{
  "success": true,
  "message": "user registered successfully",
  "data": { "id": "…", "email": "user@example.com", "created_at": "…" }
}
```

Errors: `409` if the email is already registered, `400` on invalid payload.

#### Login

`POST /api/v1/auth/login` — public.

Body:

```json
{ "email": "user@example.com", "password": "password123" }
```

Responds `200` with tokens:

```json
{
  "success": true,
  "message": "login successful",
  "data": {
    "access_token": "…",
    "refresh_token": "…",
    "token_type": "Bearer",
    "expires_in": 900
  }
}
```

Errors: `401` on invalid credentials.

#### Current user

`GET /api/v1/auth/me` — authenticated.

Responds `200` with the authenticated user:

```json
{
  "success": true,
  "message": "current user retrieved successfully",
  "data": { "id": "…", "email": "user@example.com", "created_at": "…" }
}
```

### Videos

All video routes are authenticated and enforce ownership: a video can only be read, polled, or deleted by the user who uploaded it. Access to another user's video returns `403`.

#### Upload video

`POST /api/v1/videos` — authenticated, `multipart/form-data`.

Field `file` (video file, up to 2 GB). Responds `201` with the video ID and its initial status:

```json
{
  "success": true,
  "message": "video uploaded successfully",
  "data": { "id": "…", "status": "queued" }
}
```

#### List videos

`GET /api/v1/videos` — authenticated.

Responds `200` with the user's videos, newest first:

```json
{
  "success": true,
  "message": "videos retrieved successfully",
  "data": [
    {
      "id": "…",
      "user_id": "…",
      "original_filename": "clip.mp4",
      "storage_key": "…/clip.mp4",
      "mime_type": "video/mp4",
      "size": 123456,
      "status": "completed",
      "created_at": "…",
      "updated_at": "…"
    }
  ]
}
```

#### Get video

`GET /api/v1/videos/:id` — authenticated, owner only.

Responds `200` with a single video object (same shape as list items). Errors: `404` unknown id, `403` another user's video.

#### Get video status

`GET /api/v1/videos/:id/status` — authenticated, owner only.

Responds `200` with the processing status, intended for polling:

```json
{
  "success": true,
  "message": "video status retrieved successfully",
  "data": { "id": "…", "status": "processing" }
}
```

Possible statuses: `uploaded`, `queued`, `processing`, `completed`, `failed`.

#### Create playback session

`GET /api/v1/videos/:id/playback` — authenticated, owner only.

Issues a short-lived, video-scoped token for playback. Both URLs are relative to the API base URL and need no `Authorization` header:

```json
{
  "success": true,
  "message": "playback session created",
  "data": {
    "token": "<signed-playback-jwt>",
    "expires_at": "2026-08-03T10:15:00Z",
    "hls_url": "/playback/<signed-playback-jwt>/hls/master.m3u8",
    "thumbnail_url": "/playback/<signed-playback-jwt>/thumbnail"
  }
}
```

Responds `409` when the video has not completed processing. Tokens expire after `PLAYBACK_TOKEN_TTL` (one hour by default).

#### Stream signed playback

`GET /api/v1/playback/:token/hls/*path` — no Authorization header required.

`GET /api/v1/playback/:token/thumbnail` — no Authorization header required.

The token must be a valid, unexpired playback token. Because the token is in the URL path, relative HLS playlist entries inherit it automatically for variant playlists and segments. Invalid or expired tokens return `401`; a token for a video that is not complete returns `409`; missing assets return `404`. Playlists are served with a short private cache lifetime, while segments and thumbnails use a one-hour private cache. Local storage also supports byte-range requests for clients that ask for them.

#### Get thumbnail with bearer auth

`GET /api/v1/videos/:id/thumbnail` — authenticated, owner only.

Streams the generated JPEG poster for a completed video. Responds `409` while processing is incomplete and `404` when the stored poster is missing.

#### Stream HLS with bearer auth

`GET /api/v1/videos/:id/hls/*path` — authenticated, owner only.

Streams generated HLS playlists and segments for a completed video. The master playlist is available at `/api/v1/videos/:id/hls/master.m3u8`.

#### Delete video

`DELETE /api/v1/videos/:id` — authenticated, owner only.

Removes the video record and its stored source object. Responds `204 No Content`. Errors: `404` unknown id, `403` another user's video.

## Screenshots

Screenshots are not yet captured. The following placeholders will be filled as the UI stabilizes:

| Page | Description | Screenshot |
|---|---|---|
| Landing page | Marketing page with hero, workflow, features, pricing, FAQ, and CTA sections | `docs/screenshots/landing.png` |
| Login | Email/password sign-in with validation | `docs/screenshots/login.png` |
| Dashboard | Overview with video library and processing badges | `docs/screenshots/dashboard.png` |
| Upload flow | Drag-and-drop upload with progress indicator | `docs/screenshots/upload.png` |

## Development Philosophy

**Small packages, narrow interfaces.** Backend code lives in `internal/*` packages that each own one concern. Dependencies flow in one direction — handlers call services, services call repositories — and services depend on interfaces they define, never on concrete implementations. This is what makes the video service testable with in-memory mocks and the worker independent of the API process.

**Infrastructure as seams.** Storage, queue, and transcoding are all behind interfaces with real, runnable implementations. The local filesystem and S3 drivers share one storage contract, and swapping Redis for another broker should never touch business logic.

**Failures are explicit.** Uploads roll back orphaned objects, jobs that fail transiently are retried inside a bounded window, and permanent failures land in a `failed` terminal state instead of looping forever. Error responses are a single standard envelope so clients and the frontend handle errors uniformly.

**Conventions.**
- Go code is formatted with `gofmt` and vetted with `go vet`; every new feature ships with tests (`go test ./...`)
- Frontend code passes `pnpm lint` (ESLint) and TypeScript's strict mode
- SQL migrations live in `migrations/`; schema changes must update both the SQL file and the GORM model
- Handlers stay thin: request parsing and error mapping only, no business logic
- Status transitions and ownership checks are enforced in the service layer, never left to handlers

## Roadmap

The following milestones follow naturally from the current implementation:

1. **Realtime status** — replace 5-second polling with WebSocket or SSE updates pushed from the worker.
2. **Deployment** — Kubernetes manifests and CI/CD for the API, worker, and web application.
3. **Observability** — request metrics, worker job metrics (duration, failure rate), and structured log aggregation.

## Contributing

Contributions are welcome. The project favors small, focused changes over large rewrites.

### Workflow

1. Fork the repository and create a branch from `main`:
   - `feat/…` for new features
   - `fix/…` for bug fixes
   - `docs/…` for documentation
2. Keep changes scoped to the branch's purpose.
3. Ensure the full test suite and linting pass:

   ```bash
   go build ./...
   go vet ./...
   go test ./...
   cd apps/web && pnpm lint
   ```

4. Open a pull request against `main` describing what changed and why, referencing any related issue.

### Commits

Commit messages follow the repository's existing style — short imperative summaries, optionally scoped:

```text
feat(videos): implement transcoding worker pipeline
fix(queue): reclaim pending messages for retry
enhance dashboard
```

### Formatting

- Go: `gofmt` and `go vet` clean; no unused exports; interfaces at the point of use
- Frontend: TypeScript strict mode; ESLint clean; no unused imports
- SQL: new migrations get a sequential `NNN_` prefix

## License

MIT
