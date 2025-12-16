# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Overview

Nebula is an enterprise-grade USD (Universal Scene Description) file management system for robot simulation training, designed to be compatible with NVIDIA Omniverse Nucleus. It deploys within compute centers (not cloud) to manage USD files, provide real-time collaborative editing, and sync across multiple data centers.

**Key Architecture Points:**
- Deployed in **compute center LANs**, not public cloud (data stays local for cost control)
- Integrates with existing systems: **Nexus** (Scala, public cloud) → **Neuro** (FastAPI, gateway) → **Nebula** (Go, file management)
- Supports **Isaac Sim** containers via `omni://` protocol
- Multi-center P2P synchronization between Nebula instances

## Build and Development Commands

### Initial Setup
```bash
# Install development tools (protoc plugins, linters)
make dev-init

# Generate gRPC code from proto definitions (required before first build)
make proto
```

### Local Development
```bash
# Start dependencies (MinIO, PostgreSQL, Redis) via Docker Compose
make dev-up

# Run Nebula locally (ensure dependencies are running)
make run

# Stop dependencies
make dev-down
```

### Build and Test
```bash
# Build binary to bin/nebula
make build

# Run all tests with race detection
make test

# Generate test coverage report (creates coverage.html)
make test-coverage

# Format code
make fmt

# Run linters (requires golangci-lint)
make lint
```

### Testing Specific Components
```bash
# Test a single package
go test -v ./pkg/storage/...

# Run a specific test
go test -v -run TestMinIOStorage ./pkg/storage/

# Integration tests (if tag exists)
go test -tags=integration ./test/integration/...
```

### Docker and Kubernetes
```bash
# Build Docker image (tags with git version)
make docker-build

# Deploy all services to K8s (namespace, MinIO, PostgreSQL, Redis, Nebula)
make k8s-deploy

# Check deployment status
make k8s-status

# View Nebula logs
make k8s-logs

# Remove from K8s
make k8s-delete
```

## Architecture Overview

### Three-Layer Architecture

1. **Storage Layer** (`pkg/storage/`)
   - `minio.go`: S3-compatible object storage client with streaming upload/download
   - `database.go`: PostgreSQL for file metadata (schema auto-initialized on startup)
   - `redis.go`: Caching and distributed locking

2. **Business Logic Layer**
   - `pkg/api/grpc/`: gRPC service implementations
     - `file_service.go`: Streaming file upload/download (handles multi-GB files via io.Pipe)
     - Service registration in `register.go`
   - `pkg/collab/`: Collaborative editing engine
     - `engine.go`: USD Layer-based session management (each user gets separate layer)
     - `lock.go`: Redis-based distributed locks for Prim-level granularity
   - `pkg/nucleus/`: Omniverse Nucleus protocol adapter
     - `adapter.go`: Parses `omni://` URLs, manages USD Stage lifecycle
   - `pkg/sync/`: Cross-data-center synchronization
     - `manager.go`: P2P file sync with compression (Zstandard)

3. **Configuration** (`pkg/config/`)
   - Loads from `config/config.yaml` or environment variables
   - Uses Viper for flexible config management

### Key Design Patterns

**Streaming File Transfer**: Upload/download uses bidirectional gRPC streaming with io.Pipe to handle large files without loading into memory. First message contains metadata, subsequent messages contain chunks.

**USD Layer Collaboration**: Each collaborative session creates:
- Base layers (read-only, shared)
- User-specific layers (writable by owner)
- Session combines layers using USD composition

**Distributed Locking**: Redis SETNX for acquiring locks on USD Prims. Lua scripts ensure atomic release (only lock holder can release).

**Cross-Center Sync**: Manager runs worker goroutines consuming sync queue. Files are streamed with Zstandard compression to peer Nebula instances via gRPC.

### Service Initialization Flow

`main.go` initializes in this order:
1. Logger (zap production)
2. Config (from YAML + env vars)
3. Storage layer (MinIO, PostgreSQL, Redis)
4. Business layer (CollabEngine, NucleusAdapter, SyncManager)
5. gRPC server with registered services
6. HTTP server for health checks and metrics
7. Graceful shutdown on SIGINT/SIGTERM

## Critical Implementation Details

### Protobuf Code Generation

**Always run `make proto` after modifying `proto/nebula.proto`**. Generated code goes to `pkg/api/grpc/pb/` (gitignored).

The proto file defines four main services:
- `NebulaFileService`: File CRUD with streaming
- `NebulaCollabService`: Real-time collaboration (sessions, locks, deltas)
- `NebulaSyncService`: Cross-center synchronization
- `NebulaNucleusService`: Omniverse compatibility

### USD Processing with Python

`scripts/usd_diff.py` is called from Go code to:
- Compute deltas between USD layers
- Parse USD dependencies (References/Payloads)

Requires `usd-core` Python package (installed in Dockerfile).

### Environment Variables

Required for operation:
- `MINIO_ACCESS_KEY`, `MINIO_SECRET_KEY`: MinIO credentials
- `DB_PASSWORD`: PostgreSQL password
- `REDIS_PASSWORD`: Redis password (optional)

These override values in `config/config.yaml`.

### Kubernetes Deployment

**Important**: Production deployment requires:
- 4+ nodes for MinIO distributed mode (EC 2+2 erasure coding)
- StorageClass configuration for PersistentVolumes
- Updating secrets in `deploy/k8s/minio.yaml` and `deploy/k8s/postgres.yaml`

MinIO headless service enables StatefulSet pods to discover each other via DNS:
`minio-{0...3}.minio.nebula-system.svc.cluster.local`

### Integration with Neuro (FastAPI Gateway)

Neuro communicates with Nebula via gRPC. When implementing Neuro client:
1. Import generated proto from Nebula
2. Use streaming RPCs for file operations
3. Pass JWT tokens in gRPC metadata for authentication
4. WebSocket connections for collaboration should proxy through Neuro to Nebula

## Common Patterns

### Adding a New gRPC Service

1. Define service and messages in `proto/nebula.proto`
2. Run `make proto` to generate code
3. Implement server in `pkg/api/grpc/`
4. Register in `pkg/api/grpc/register.go`
5. Wire up in `cmd/nebula/main.go`

### Implementing Streaming Upload/Download

Follow pattern in `file_service.go`:
- Use `io.Pipe()` for zero-copy streaming
- First message contains metadata
- Subsequent messages contain data chunks
- Run upload in goroutine, stream data through pipe

### Working with USD Files

Call Python scripts from Go:
```go
cmd := exec.Command("python3", "scripts/usd_diff.py", "diff", baseLayer, modifiedLayer)
output, err := cmd.Output()
// Parse JSON output
```

### Database Schema

Schema auto-creates on first run (see `pkg/storage/database.go`). Key tables:
- `files`: File metadata with JSONB for USD-specific fields
- `file_versions`: Version history linked to MinIO version IDs
- `audit_logs`: Audit trail

## Configuration Notes

**Config file location search order**:
1. `./config/config.yaml`
2. `/etc/nebula/config.yaml`
3. Current directory

**Default ports**:
- HTTP: 8080 (health checks, metrics)
- gRPC: 50051 (main API)

**MinIO versioning** is automatically enabled on bucket creation for version control.

## Development Workflow

When working on a new feature:

1. **Start dependencies**: `make dev-up`
2. **Generate proto** (if modified): `make proto`
3. **Run locally**: `make run`
4. **Test with grpcurl**:
   ```bash
   grpcurl -plaintext localhost:50051 list
   grpcurl -plaintext localhost:50051 grpc.health.v1.Health/Check
   ```
5. **Run tests**: `make test`
6. **Build for deployment**: `make docker-build`

## Performance Considerations

- File transfer uses 1MB chunks for streaming
- gRPC max message size: 100MB (configured in main.go)
- Database connection pool: 25 max open, 5 max idle
- Redis locks have 30s TTL by default
- MinIO distributed mode provides 180 MB/s write throughput (4 nodes)

## Debugging

**Check health**:
```bash
curl http://localhost:8080/health  # Quick liveness
curl http://localhost:8080/ready   # Checks dependencies
```

**View logs** (structured JSON):
```bash
# Local
tail -f nebula.log

# Kubernetes
kubectl logs -f deployment/nebula -n nebula-system
```

**Test gRPC with reflection** (enabled in main.go):
```bash
grpcurl -plaintext localhost:50051 describe nebula.NebulaFileService
```

## WebSocket Real-time Collaboration

Nebula provides WebSocket support for real-time collaborative editing, designed to work with 3D software (like Isaac Sim) through Neuro reverse proxy.

### WebSocket Endpoint

**URL**: `ws://localhost:8080/ws`

Connects 3D clients → Neuro (FastAPI) → Nebula (WebSocket) for real-time sync.

### Message Protocol

All messages follow this format:
```json
{
  "type": "message_type",
  "request_id": "optional-id",
  "timestamp": "2024-01-01T00:00:00Z",
  "data": { /* message-specific data */ }
}
```

### Client-to-Server Messages

| Message Type | Purpose | Data Structure |
|-------------|---------|----------------|
| `auth` | Authenticate user | `{ "user_id": "alice", "token": "jwt-token" }` |
| `join_session` | Join/create session | `{ "session_id": "...", "stage_url": "omni://..." }` |
| `leave_session` | Leave session | `{}` |
| `apply_delta` | Apply USD changes | `{ "session_id": "...", "delta": {...} }` |
| `acquire_lock` | Lock Prim for editing | `{ "session_id": "...", "prim_path": "/Robot/Arm", "ttl": 30 }` |
| `release_lock` | Release Prim lock | `{ "session_id": "...", "prim_path": "/Robot/Arm" }` |
| `undo` | Undo last change | `{ "session_id": "..." }` |
| `redo` | Redo change | `{ "session_id": "...", "delta_timestamp": "..." }` |
| `ping` | Heartbeat | `{}` |

### Server-to-Client Messages

| Message Type | Purpose | When Sent |
|-------------|---------|-----------|
| `auth_result` | Auth status | After `auth` |
| `session_joined` | Join success | After `join_session` |
| `delta_broadcast` | USD changes from others | When another user applies Delta |
| `lock_update` | Lock status change | When locks acquired/released |
| `user_joined` | User entered session | When someone joins |
| `user_left` | User exited session | When someone leaves |
| `pong` | Heartbeat response | After `ping` |
| `error` | Error occurred | On any error |

### Connection Flow

```
1. Connect to ws://localhost:8080/ws
2. Send auth message → Receive auth_result
3. Send join_session → Receive session_joined
4. Start editing:
   - Send acquire_lock → Receive success
   - Send apply_delta → Receive success
   - Other users receive delta_broadcast
   - Send release_lock → Receive success
5. Send leave_session when done
```

### Delta Structure

```json
{
  "session_id": "uuid",
  "delta": {
    "layer_path": "sessions/uuid/user_alice.usd",
    "changes": [
      {
        "prim_path": "/Robot/Arm/Joint1",
        "operation": "Modify",
        "attributes": {
          "xformOp:translate": [1.0, 2.0, 3.0],
          "xformOp:rotateXYZ": [0, 45, 0]
        }
      }
    ],
    "timestamp": "2024-01-01T00:00:00Z",
    "author": "alice"
  }
}
```

**Operations**: `Add`, `Modify`, `Delete`, `SetMetadata`

### Testing WebSocket

```bash
# Run test clients
go run test_websocket_client.go

# Or use browser/Postman WebSocket clients
# Connect to: ws://localhost:8080/ws
```

### WebSocket + Redis Pub/Sub Architecture

Nebula uses **dual-channel broadcasting**:

1. **WebSocket** - Direct push to connected clients (same Nebula instance)
2. **Redis Pub/Sub** - Cross-instance sync (distributed Nebula deployments)

When a Delta is applied:
```
User applies Delta → Nebula processes
  ├─→ WebSocket broadcast (instant, local clients)
  └─→ Redis Pub/Sub publish (cross-instance sync)
```

### Integration with Neuro (FastAPI)

Neuro acts as reverse proxy for WebSocket connections:

```
Isaac Sim → Neuro (ws://neuro/ws) → Nebula (ws://nebula:8080/ws)
```

Neuro responsibilities:
- JWT authentication
- Connection routing
- Load balancing across Nebula instances
- Connection monitoring

### Features

✅ **Real-time Delta Push** - Changes broadcast to all session participants
✅ **Lock Management** - Distributed locking via Redis
✅ **Conflict Resolution** - Attribute-level merge strategy
✅ **Heartbeat** - Automatic connection health checks
✅ **Graceful Reconnect** - Client can rejoin session after disconnect
✅ **Multi-instance Support** - Redis Pub/Sub for cross-instance sync
