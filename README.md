# 🔐 Go Temp Vault

A secure, self-destructing file vault REST API built in Go. Upload any file — it gets encrypted at rest with AES-256 streaming encryption — and share it via a unique link. Secrets auto-expire after a configurable TTL and support **burn-after-read** (self-destruct on first access).

Inspired by services like [OneTimeSecret](https://onetimesecret.com/) and [PrivateBin](https://privatebin.info/).

## ✨ Features

- **AES-256 Streaming Encryption** — Files are encrypted/decrypted as IO streams using MinIO SIO, never loaded entirely into memory
- **Burn After Read** — Optional self-destruct: secret is permanently deleted from memory and disk after first access
- **Configurable TTL** — Set expiration from 1 minute to 30 days (supports minutes, hours, days)
- **Auto Cleanup** — Background worker listens to Redis keyspace notifications and deletes expired files from disk
- **File Type Detection** — Automatically detects content type for inline browser display
- **Health Check** — Built-in `/health` endpoint for monitoring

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

**Key Design Patterns:**
- **Strategy Pattern** — Encryption is abstracted behind a `StreamCrypter` interface, allowing easy algorithm swaps
- **Dependency Injection** — All layers are wired via constructor injection
- **Stream Wrapper** — Custom `io.ReadCloser` triggers burn-after-read deletion precisely when the HTTP response completes

## 🛠️ Tech Stack

| Technology | Purpose |
|---|---|
| **Go** | Core language |
| **Gin** | HTTP framework |
| **Redis** | Metadata storage, TTL-based expiration, keyspace notifications |
| **MinIO SIO** | AES-256 streaming encryption/decryption |
| **Docker** | Containerization |

## 🚀 Quick Start

### Docker (Recommended)

```bash
# Clone the repository
git clone https://github.com/yourusername/go-temp-vault.git
cd go-temp-vault

# Configure environment
cp .env.example .env
# Edit .env and set a secure 32-byte MASTER_KEY

# Start the full stack
docker-compose up --build
```

### Local Development

**Prerequisites:** Go 1.25+, Redis running on localhost:6379

```bash
# Configure environment
cp .env.example .env

# Install dependencies
go mod download

# Run the server
go run ./server
```

## 📡 API Usage

### Upload a Secret

```bash
curl -X POST http://localhost:8080/api/v1/secrets \
  -F "file=@document.pdf" \
  -F "duration=30" \
  -F "duration_type=minute" \
  -F "burn_after_read=true"
```

**Response:**
```json
{
  "id": "a1b2c3d4-e5f6-7890-abcd-ef1234567890",
  "message": "Secret created successfully"
}
```

### Retrieve a Secret

```bash
curl http://localhost:8080/api/v1/secrets/{id} --output downloaded_file.pdf
```

> If `burn_after_read` is enabled, the file is **permanently deleted** after this request.

### Health Check

```bash
curl http://localhost:8080/health
```

## ⚙️ Configuration

| Variable | Description | Default |
|---|---|---|
| `PORT` | Server port | `8080` |
| `REDIS_URL` | Redis connection address | `localhost:6379` |
| `REDIS_PASSWORD` | Redis password | _(empty)_ |
| `REDIS_DB` | Redis database number | `0` |
| `MASTER_KEY` | 32-byte encryption key | _(required)_ |
| `STORAGE_PATH` | Directory for encrypted files | `./storage/` |

## 📁 Project Structure

```
go_temp_vault/
├── server/
│   └── main.go              # Entry point, dependency wiring
├── internal/
│   ├── config/              # Constants and configuration
│   ├── controller/          # HTTP handlers + tests
│   ├── model/               # Domain models and DTOs
│   ├── repository/          # Redis + disk storage (interface + implementation)
│   ├── service/             # Business logic, encryption pipeline
│   ├── utils/cryption/      # StreamCrypter interface + SIO implementation
│   └── worker/              # Background expiration listener
├── Dockerfile
├── docker-compose.yaml
└── .env.example
```

## 🧪 Running Tests

```bash
go test ./... -v
```
