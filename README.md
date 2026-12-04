# 🔐 Go Temp Vault

A secure, self-destructing file vault REST API built in Go. Upload any file. It is encrypted at rest with authenticated streaming encryption, and you share it through a unique ID. Secrets expire automatically after a TTL of up to 24 hours, and support **burn-after-read**: the first successful download deletes the secret.

Inspired by services like [OneTimeSecret](https://onetimesecret.com/) and [PrivateBin](https://privatebin.info/).

## ✨ Features

- **Streaming encryption at rest.** Files are encrypted with MinIO SIO (DARE format, AES-256-GCM, or ChaCha20-Poly1305 on CPUs without AES hardware) while they are uploaded. Plaintext is never written to disk, not even to a temp file, and files are never loaded fully into memory.
- **Uploads up to 5 GB**, with constant memory use. Larger requests are rejected with `413`.
- **Atomic burn-after-read.** The secret is claimed in Redis before the file is opened, so even concurrent requests get it **exactly once**. It is deleted from Redis and disk.
- **Time-limited secrets.** The lifetime is 1 minute to 24 hours (minutes, hours or days), with a default of 24 hours.
- **Automatic cleanup.** A Redis keyspace listener deletes expired files right away, and a periodic sweeper removes any file whose secret no longer exists.
- **Safe downloads.** Files are always served as `attachment` with `X-Content-Type-Options: nosniff` and `Content-Security-Policy: sandbox`, so an uploaded HTML or SVG file cannot run scripts on the API's origin.
- **Input validation.** Secret IDs must be canonical UUIDs, filenames are sanitized, and executables are rejected by extension and by content signature.
- **Operational basics.** The app has a `/health` endpoint, structured logs (`log/slog`), graceful shutdown and server timeouts.

## 🛡️ Threat Model

**What it protects against:**
- Reading stored files from disk or backups without the master key. Each file is encrypted and authenticated, so tampering or truncation is detected when it is decrypted.
- A burn-after-read secret being downloaded more than once, including by concurrent requests.
- Secrets outliving their TTL: Redis expires the metadata, and the listener and sweeper remove the encrypted file.
- Uploaded content being executed in a visitor's browser (stored XSS).

**What it does *not* protect against:**
- A compromised server or host, or anyone who has the `MASTER_KEY`. Encryption happens on the server, not end-to-end.
- Network eavesdropping. The app speaks plain HTTP, so run it behind a TLS-terminating reverse proxy.
- Anyone who learns a secret's ID. The ID is the only access token, so share it over a trusted channel.
- Abuse: there is no rate limiting or authentication yet (see Future Plans).

## 🏗️ Architecture

```
Client
  │
  ▼
┌─────────────────────┐
│   Gin HTTP Server    │ ◄── Controller Layer (validation, request handling)
├─────────────────────┤
│   Service Layer      │ ◄── Business logic, encryption pipeline, burn-after-read
├─────────────────────┤
│   Repository Layer   │ ◄── Redis (metadata + TTL) + Disk (encrypted files)
└────────┬────────────┘
         │
    ┌────┴─────┐
    │          │
  Redis      Disk
 (metadata)  (.enc files)
```

### Upload and download flow

```
Upload   POST /api/v1/secrets  (multipart: fields first, then the file)

  request body ──► MaxBytesReader (5 GB) ──► multipart stream ──► sniff content type
               ──► count bytes ──► encrypt (SIO) ──► <storage>/<id>.enc
               ──► SET <id> {metadata} EX <ttl>  in Redis         ──► 201 {id}

Download  GET /api/v1/secrets/:id

  validate UUID ──► GET <id> from Redis ──► burn-after-read? DEL <id> (only one request wins)
                ──► open <id>.enc ──► decrypt (SIO) ──► stream as attachment ──► 200
                ──► on close: burn-after-read? delete <id>.enc
```

**Key design patterns:**
- **Strategy pattern.** Encryption sits behind a `StreamCrypter` interface, so the algorithm can be swapped easily.
- **Dependency injection.** All layers, the storage path and the limits are wired through constructors in `server/main.go`.
- **Stream wrapper.** A custom `io.ReadCloser` deletes the burned file exactly when the HTTP response finishes.

### How burn-after-read and expiry work

- **Atomic claim.** For a burn-after-read secret, the download first runs `DEL <id>` in Redis. Redis runs `DEL` atomically, so exactly one request sees "1 key removed" and streams the file. Every concurrent request gets `404` and never opens the file. The file itself is deleted when the response stream closes.
- **Client disconnects.** If the client disconnects during a burn-after-read download, the secret still counts as used (fail-safe).
- **Expiry.** Redis expires the metadata key at the TTL. The expiration listener subscribes to `__keyevent@<db>__:expired` and deletes the matching `.enc` file. This needs `notify-keyspace-events` to be enabled; `docker-compose.yaml` turns it on.
- **Sweeper.** Keyspace events are fire-and-forget: events are lost while the app is down. The orphan cleaner therefore runs at startup and every 5 minutes. It deletes `.enc` files older than 10 minutes whose key no longer exists in Redis. While Redis is unreachable it deletes nothing.

## 🛠️ Tech Stack

| Technology | Purpose |
|---|---|
| **Go** | Core language |
| **Gin** | HTTP framework |
| **Redis** | Metadata storage, TTL-based expiration, keyspace notifications |
| **MinIO SIO** | Authenticated streaming encryption (DARE, AES-256-GCM) |
| **Docker / Docker Compose** | Containerization (app + Redis) |
| **GitHub Actions** | CI: gofmt, `go vet`, `go test -race`, build |

## 🚀 Quick Start

### Docker Compose (Recommended)

```bash
# Clone the repository
git clone https://github.com/B4rakH/go_temp_vault.git
cd go_temp_vault

# Configure environment
cp .env.example .env
# Generate a master key and paste it into MASTER_KEY= in .env
openssl rand -hex 32

# Start the app and Redis
docker compose up --build

# Check that it is running
curl http://localhost:8080/health
```

### Local Development

**Prerequisites:** Go 1.25+, and Redis on `localhost:6379` with keyspace notifications enabled (`redis-server --notify-keyspace-events Ex`).

```bash
# Configure environment (set MASTER_KEY as above)
cp .env.example .env

# Install dependencies
go mod download

# Run the server
go run ./server
```

## 📡 API Usage

All error responses are JSON: `{"error": "..."}`.

### Upload a Secret

`POST /api/v1/secrets` with `multipart/form-data`. The upload is streamed, so **the form fields must come before the `file` part**. A field sent after the file is rejected with `400`; it is not silently ignored.

| Field | Type | Default | Notes |
|---|---|---|---|
| `duration` | integer | `24` | Must be at least 1 |
| `duration_type` | `minute` \| `hour` \| `day` | `hour` | The total lifetime must be between 1 minute and 24 hours |
| `burn_after_read` | boolean | `false` | Delete the secret after its first download |
| `file` | file | _(required)_ | Max 5 GB, and **must be the last part** |

```bash
curl -X POST http://localhost:8080/api/v1/secrets \
  -F "duration=30" \
  -F "duration_type=minute" \
  -F "burn_after_read=true" \
  -F "file=@document.pdf"
```

**Response `201 Created`:**
```json
{
  "id": "a1b2c3d4-e5f6-4890-abcd-ef1234567890",
  "message": "Secret created successfully"
}
```

| Status | When |
|---|---|
| `201` | The secret was stored |
| `400` | The request is not multipart, the file is missing, a field is invalid or comes after the file, the TTL is out of range, the body is truncated or malformed, or the file type is blocked (executables) |
| `413` | The body exceeds the 5 GB limit; nothing is stored |
| `500` | Encryption, disk or Redis failure |

### Retrieve a Secret

`GET /api/v1/secrets/{id}`. The file is streamed back as a download (`Content-Disposition: attachment`) with its original filename.

```bash
curl http://localhost:8080/api/v1/secrets/{id} --output downloaded_file.pdf
```

> If `burn_after_read` was set, the first successful request permanently deletes the secret. Every later or concurrent request gets `404`.

| Status | When |
|---|---|
| `200` | The file is streamed |
| `400` | The ID is not a canonical lowercase UUID |
| `404` | The secret never existed, has expired, or was already burned |
| `500` | Redis, disk or decryption failure |

### Health Check

`GET /health` returns `200 {"status":"healthy","redis":"connected"}`, or `503 {"status":"unhealthy","redis":"disconnected"}` when Redis is unreachable.

```bash
curl http://localhost:8080/health
```

## ⚙️ Configuration

| Variable | Description | Default |
|---|---|---|
| `PORT` | Server port | `8080` |
| `REDIS_URL` | Redis connection address (e.g. `localhost:6379`) | _(required)_ |
| `REDIS_PASSWORD` | Redis password | _(empty)_ |
| `REDIS_DB` | Redis database number | `0` |
| `MASTER_KEY` | Encryption key: 32 random bytes as **64 hex characters**. Generate with `openssl rand -hex 32` | _(required)_ |
| `STORAGE_PATH` | Directory for encrypted files | `./storage/` |

Variables are read from the environment. For local development a `.env` file in the working directory is loaded automatically if present; it is **not** required (and not shipped) in Docker, where `docker-compose` injects the values. All configuration errors are reported together at startup.

**Fixed limits** (in `internal/config/config.go`):

| Limit | Value |
|---|---|
| Max upload size | 5 GB |
| Secret lifetime | 1 minute to 24 hours, default 24 hours |
| Orphan sweep | At startup and every 5 minutes; only files older than 10 minutes |
| Server timeouts | 10 s to send request headers; idle keep-alive connections close after 120 s. There is no overall read or write timeout, because large transfers are legitimate |

## 📁 Project Structure

```
go_temp_vault/
├── server/
│   └── main.go              # Entry point, dependency wiring, graceful shutdown
├── internal/
│   ├── config/              # Environment config, limits
│   ├── controller/          # HTTP handlers (streaming upload, safe download) + tests
│   ├── model/               # Domain models and DTOs
│   ├── repository/          # Redis + disk storage, atomic burn-after-read claim
│   ├── service/             # Business logic, TTL rules, encryption pipeline
│   ├── utils/cryption/      # StreamCrypter interface + SIO implementation
│   ├── utils/validation/    # File, filename and secret ID validation
│   └── worker/              # Expiration listener + orphan file sweeper
├── .github/workflows/ci.yml # CI pipeline
├── Dockerfile
├── docker-compose.yaml
└── .env.example
```

## 🧪 Running Tests

```bash
go test ./...

# With the race detector (needs CGO and a C compiler; CI runs this on every push)
go test -race ./...
```

The tests use an in-memory Redis ([miniredis](https://github.com/alicebob/miniredis)) and a temporary storage directory for each test. No external services are needed.

## 🗺️ Future Plans

- [ ] Rate limiting per IP
- [ ] CORS middleware for frontend integration
- [ ] Swagger/OpenAPI documentation
- [ ] View count tracking
- [ ] More unit and integration tests
