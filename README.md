# Plain API

REST API backend untuk **Plain** (Kanban task manager) yang dibangun dengan **Go**, **Gin**, dan **PostgreSQL** menggunakan *layered architecture* (`handler -> service -> repository`) serta paket utilitas bersama (`lib`).

> **Kontrak API (Single Source of Truth):** Lihat [`../docs/API_Contract.md`](../docs/API_Contract.md) untuk spesifikasi lengkap request, response, validasi, kode error, cookie, dan header.

---

## Tech Stack

- **Runtime & Framework:** Go `1.26.4`, Gin (`github.com/gin-gonic/gin`)
- **Database & Migrasi:** PostgreSQL 16 (`github.com/jackc/pgx/v5/pgxpool`), `golang-migrate`
- **Konfigurasi & Logging:** `github.com/joho/godotenv`, `log/slog` (JSON terstruktur + `X-Request-Id`)
- **Keamanan:** Argon2id (`golang.org/x/crypto/argon2`), HS256 JWT (15 menit), Refresh Token Rotation di cookie `httpOnly` `plain_refresh_token` (7 hari), isolasi kepemilikan (*anti-IDOR*), dan *rate limiting* login (`10 req/menit/IP`)
- **Pengujian:** `testing`, `testify`, `testcontainers-go`

---

## Struktur Direktori

```text
api/
├── cmd/api/
│   ├── main.go                 # Bootstrap config, DB pool, server HTTP & graceful shutdown
│   └── test/                   # E2E integration test (14 endpoint + PostgreSQL testcontainers)
├── internal/
│   ├── config/                 # Loader & validator env (.env via godotenv) serta pgxpool
│   ├── handler/                # Gin HTTP handler, binding/validasi & mapping error JSON
│   ├── lib/                    # Utilitas non-layered (argon2, JWT/refresh token, fractional position, cookie, rate limiter, context)
│   ├── middleware/             # HTTP middleware (RequestID, Logger, Recovery, CORS, JWTAuth, RateLimit)
│   ├── model/                  # Domain structs, enum (TaskStatus, TaskPriority) & error mapping
│   ├── repository/             # Query PostgreSQL terparameterisasi & transaksi atomik
│   ├── router/                 # Dependency wiring & registrasi rute /api/v1/*
│   └── service/                # Aturan bisnis murni (auth, project, task)
│   # Setiap package di atas memiliki subfolder test/ untuk unit, stress, atau integration test
├── migrations/                 # Migrasi SQL berurutan (000001..000004)
├── Dockerfile                  # Build multi-stage non-root (UID 10001)
└── .air.toml                   # Konfigurasi hot-reload lokal
```

---

## Konfigurasi Environment

Aplikasi membaca environment variable dari OS environment serta memuat file `.env` secara otomatis melalui `godotenv.Load()` bila file tersebut tersedia (jika `.env` tidak ditemukan, seperti di Railway/container produksi, aplikasi tetap berjalan menggunakan environment variable dari platform). Untuk pengembangan lokal, salin template terlebih dahulu:

```bash
cp .env.example .env
```

| Variabel | Wajib | Default | Keterangan |
| --- | --- | --- | --- |
| `DATABASE_URL` | Ya | - | Connection string PostgreSQL (`postgres://user:pass@host:5432/db?sslmode=disable`) |
| `JWT_SECRET` | Ya | - | Rahasia penandatangan HS256 JWT, minimal **32 karakter** |
| `ALLOWED_ORIGIN` | Ya | - | Origin frontend untuk CORS dengan `AllowCredentials: true` (mis. `http://localhost:5173`) |
| `PORT` | Tidak | `8080` | Port HTTP server (`1`–`65535`) |
| `APP_ENV` | Tidak | `development` | Salah satu dari `development`, `staging`, `production`, atau `test` (`production` mengaktifkan `Secure` cookie & Gin release mode) |

---

## Migrasi & Menjalankan Secara Lokal

### 1. Jalankan Migrasi Database

Pastikan PostgreSQL aktif dan `migrate` CLI terpasang:

```bash
migrate -path ./migrations -database "$DATABASE_URL" up
```

Untuk rollback seluruh migrasi saat pengembangan:

```bash
migrate -path ./migrations -database "$DATABASE_URL" down -all
```

### 2. Jalankan Server API

```bash
# Standar
go run ./cmd/api

# Atau dengan hot-reload menggunakan Air (.air.toml)
air
```

Verifikasi server berjalan:

```bash
curl -i http://localhost:8080/api/v1/healthz
```

---

## Ringkasan Endpoint (`/api/v1`)

Seluruh rute selain `/healthz` dan `/auth/*` wajib menyertakan header `Authorization: Bearer <access_token>`.

| Modul | Method & Path | Auth | Keterangan |
| --- | --- | --- | --- |
| Health | `GET /api/v1/healthz` | Publik | Cek status API dan koneksi PostgreSQL |
| Auth | `POST /api/v1/auth/register` | Publik | Registrasi akun & set cookie refresh token |
| Auth | `POST /api/v1/auth/login` | Publik | Login (dibatasi `10` percobaan/menit/IP) |
| Auth | `POST /api/v1/auth/refresh` | Cookie | Rotasi refresh token & perbarui access token |
| Auth | `POST /api/v1/auth/logout` | Cookie | Cabut refresh token & hapus cookie |
| Projects | `GET /api/v1/projects` | JWT | Daftar proyek milik pengguna |
| Projects | `POST /api/v1/projects` | JWT | Buat proyek baru (`1–80` karakter) |
| Projects | `PATCH /api/v1/projects/:id` | JWT | Ubah nama proyek milik pengguna |
| Projects | `DELETE /api/v1/projects/:id` | JWT | Hapus proyek beserta seluruh tugasnya |
| Tasks | `GET /api/v1/projects/:id/tasks` | JWT | Daftar tugas dalam proyek milik pengguna |
| Tasks | `POST /api/v1/projects/:id/tasks` | JWT | Tambah tugas ke kolom target (`todo \| doing \| done`) |
| Tasks | `PATCH /api/v1/tasks/:id` | JWT | Ubah judul/prioritas tugas |
| Tasks | `POST /api/v1/tasks/:id/move` | JWT | Pindah kolom/posisi kartu (*fractional positioning* + auto-rebalance) |
| Tasks | `DELETE /api/v1/tasks/:id` | JWT | Hapus tugas |

---

## Pengujian & Quality Gate

Karena file pengujian berada di subfolder `*/test/` pada masing-masing layer, gunakan flag `-coverpkg` saat mengukur cakupan kode. Integration test membutuhkan Docker daemon aktif untuk `testcontainers-go`.

```bash
# Linter
golangci-lint run ./...

# Unit & stress test cepat (tanpa Docker / testcontainers)
go test -short -count=1 -race ./...

# Cakupan layer spesifik (contoh: service & lib)
go test -count=1 -race -coverpkg=./internal/service ./internal/service/test/...
go test -count=1 -race -coverpkg=./internal/lib ./internal/lib/test/...

# Seluruh test suite (unit + stress 1.000 move + PostgreSQL integration test)
go test -count=1 -race -coverpkg=./internal/... ./...

# Verifikasi build binary produksi
go build -o ./tmp/api-check ./cmd/api && rm -f ./tmp/api-check
```

---

## Docker

Build image multi-stage (berjalan sebagai user non-root `10001:10001`):

```bash
docker build -t plain-api:local .
```

Jalankan container dengan menyuntikkan environment variable secara langsung (seperti di Railway/Docker) atau lewat `--env-file`:

```bash
docker run --rm -p 8080:8080 --env-file .env plain-api:local
```
