# RiskForge

[![CI](https://github.com/lathief/RiskForge/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/lathief/RiskForge/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/lathief/RiskForge)](https://github.com/lathief/RiskForge/releases)
[![API Docs](https://github.com/lathief/RiskForge/actions/workflows/pages.yml/badge.svg?branch=main)](https://lathief.github.io/RiskForge/)
![Go](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)
![Coverage](https://img.shields.io/badge/Coverage-87.4%25-brightgreen)
![License](https://img.shields.io/badge/License-MIT-blue)

English: [README.md](README.md) · Referensi API Interaktif: [Redoc (GitHub Pages)](https://lathief.github.io/RiskForge/).

| Cakupan Tes | Tes Otomatis | Latensi Mesin | Uji Stres Overload | Kontrak HTTP | Arsitektur |
|---|---|---|---|---|---|
| **87.4%** gabungan ([COVERAGE.md](docs/COVERAGE.md)) | **950+ tes `-race`** + 3 target fuzz ([TESTING.md](docs/TESTING.md)) | **25–60 µs** murni / ~25 ms E2E ([BENCHMARK.md](docs/BENCHMARK.md)) | **0 × `500`** pada 512 worker ([STRESS.md](docs/STRESS.md)) | **62 operasi OpenAPI 3.1** ([openapi.yaml](api/openapi/openapi.yaml)) | **33 ADR** ([docs/adr/](docs/adr/)) |

**Backend platform keputusan kredit dalam Go.** Tim risiko membuat versi, menguji, dan menyetujui kebijakan kredit (Risk Acceptance Criteria, scorecard, decision matrix). Sistem Loan Application meminta keputusan `APPROVE` / `REFER` / `REJECT` yang dapat diaudit dari API ini.

Dibangun sebagai **modular monolith** di atas Goravel v1.18 dengan driver HTTP Fiber resmi dan PostgreSQL 18. Proyek dikerjakan per tiket, dan setiap perubahan disertai tes, ADR, dan bukti verifikasi. Semua data sintetis.

> **Status:** Milestone 1 sampai 5, hardening operasional OPS-01 sampai OPS-06, quick wins & polesan portofolio Fase 1 (PR #24), production hardening & tuning performa Fase 2 (PR #26, [ADR 0031](docs/adr/0031-phase-2-hardening-and-performance.md)), fitur pembeda Fase 3 (`v1.0.0`, PR #27, [ADR 0032](docs/adr/0032-phase-3-differentiator-features.md)), serta remediasi audit & hardening Fase 4 ([ADR 0033](docs/adr/0033-cross-schema-read-join-boundary.md); lihat [CHANGELOG.md](CHANGELOG.md)) selesai. Temuan yang belum dikerjakan, lengkap dengan tingkat keparahan dan pekerjaan yang menutupnya, ada di [BACKLOG.md](docs/BACKLOG.md). Lihat [Roadmap](#roadmap).

## Arsitektur & siklus hidup

```mermaid
flowchart LR
    subgraph Authoring["1. Perancangan"]
        A[Katalog + Dictionary] --> B[Draft Kebijakan<br/>RAC · Scorecard · Matrix · Tes]
        B --> C[Validasi + Simulasi]
    end
    subgraph Governance["2. Tata Kelola"]
        C -->|Bekukan SHA-256| D[Approval Bertingkat<br/>Maker-Checker + Diff]
        D -->|Publikasi Atomik| E[Binding Kebijakan Aktif]
    end
    subgraph Execution["3. Keputusan & Audit"]
        E --> F[POST /decisions/evaluate<br/>Idempoten · Cache Terkompilasi]
        F --> G[Run + Trace Immutable<br/>Audit Log · /metrics]
    end
```

```mermaid
flowchart TD
    Clients[Sistem Loan Application / Tim Risiko] -->|"REST + Bearer JWT / X-API-Key"| HTTP[Lapisan HTTP Goravel + Fiber]
    subgraph Monolith["RiskForge Modular Monolith (1 proses Go)"]
        HTTP --> ID[identity]
        HTTP --> CAT[catalog]
        HTTP --> DICT[dictionary]
        HTTP --> POL[policy]
        HTTP --> ENG[decision + ruleengine + simulation]
        HTTP --> APP[approval]
        HTTP --> AUD[audit]
        ID & CAT & DICT & POL & APP --> AUD
        PLAT[platform: tx · logging · metrics · ratelimit · drain]
    end
    ID & CAT & DICT & POL & ENG & APP & AUD --> PLAT
    PLAT --> PG[(PostgreSQL 18<br/>1 skema per modul)]
```

Graf modul lengkap, urutan middleware, dan batas transaksi ada di [ARCHITECTURE.md](docs/ARCHITECTURE.md).

## Keputusan teknis yang layak dibaca

| Keputusan | Kenapa menarik | Di mana |
|---|---|---|
| **Aritmetika eksak, tanpa `float64`** | Expression aturan di-parse dengan `expr-lang/expr`, tetapi tidak dijalankan di VM-nya yang memakai float: pohon sintaks yang sudah dicek diubah menjadi closure di atas `big.Rat`, dan literal desimal dibaca ulang dari teks sumber, jadi `0.3` tepat 3/10. Skor dan batas disimpan sebagai string desimal. | [ADR 0008](docs/adr/0008-rac-rules-and-expression-language.md), [ADR 0013](docs/adr/0013-rac-evaluator.md) |
| **Bahasa expression yang default-nya menolak** | Setiap node sintaks yang boleh dipakai disebut satu per satu; yang lain, termasuk semua fungsi built-in, ditolak sebelum cek tipe. Kegagalan teknis selalu error, tidak pernah `REJECT`. | `app/modules/ruleengine/check.go`, [DECISION_ENGINE.md](docs/DECISION_ENGINE.md) |
| **Versi kebijakan yang immutable** | Submit membekukan snapshot kanonis dengan checksum SHA-256; trigger database menolak perubahan isi yang sudah beku, dan setiap keputusan mencatat checksum versi yang dipakai. | [ADR 0007](docs/adr/0007-policy-version-immutability.md) |
| **Keputusan yang idempoten** | Satu transaksi mengklaim `Idempotency-Key` dengan `INSERT ... ON CONFLICT DO NOTHING`, mengevaluasi, lalu menyimpan hasilnya; request duplikat menunggu dalam batas waktu dan mendapat keputusan yang tersimpan. | [ADR 0016](docs/adr/0016-decision-persistence-and-idempotency.md) |
| **Maker-checker dengan publikasi atomik** | Persetujuan bertingkat dengan quorum di bawah row lock; persetujuan terakhir mengarsipkan versi lama, mengaktifkan versi baru, dan memindahkan binding dalam satu transaksi, dengan urutan lock yang tetap. | [ADR 0020](docs/adr/0020-approval-state-machine.md), [ADR 0021](docs/adr/0021-atomic-publishing.md) |
| **Perilaku saat overload yang diukur** | Uji stres menemukan bahwa pada 128 worker semua request habis waktu; load shedding (`503` dengan `Retry-After`) ditambahkan karena temuan itu. | [STRESS.md](docs/STRESS.md), [ADR 0028](docs/adr/0028-load-shedding-proxy-and-limiter-overflow.md) |

## Yang ditunjukkan proyek ini

| Area | Di repositori ini |
|---|---|
| **Arsitektur** | Modular monolith dengan batas yang ditegakkan: paket `domain` dan `application` tidak mengimpor kode framework, satu skema PostgreSQL per modul (pengecualian join baca lintas-skema diatur eksplisit oleh [ADR 0033](docs/adr/0033-cross-schema-read-join-boundary.md)), dan satu composition root modular (`routes/api.go`, `routes/modules.go`). [ARCHITECTURE.md](docs/ARCHITECTURE.md) |
| **Keamanan** | Autentikasi JWT (`jti` + `token_version` + `tokens_valid_after`) dengan pencabutan sesi tunggal/semua sesi (`POST /auth/logout`), rotasi refresh token opak + deteksi replay (`POST /auth/refresh`), dan lockout eksponensial atomik per akun; API client `X-API-Key` dengan lookup prefix O(1), isolasi per produk, dan rotasi dual-key zero-downtime; API manajemen user/peran/approval-scope ADMIN dengan penegakan SoD & perlindungan last-admin berbasis advisory lock; binding JSON opsional fail-closed dan guardrail startup produksi; matriks izin teruji + peran `METRICS_SCRAPER`; bcrypt dibatasi semaphore; parsing anti-XFF satu-lintas kanan-ke-kiri dan CORS tertutup secara default; pemisahan peran DB least-privilege `riskforge_app` vs `riskforge_migrator`; cakupan `audit.events` menyeluruh. [ADR 0002](docs/adr/0002-authentication-and-rbac.md), [ADR 0031](docs/adr/0031-phase-2-hardening-and-performance.md), [ADR 0032](docs/adr/0032-phase-3-differentiator-features.md) |
| **Analitik risiko** | Evaluasi `big.Rat` eksak dengan kode alasan *adverse action* terperingkat deterministik (`SCORE_FACTOR_*`) pada keputusan `REJECT`/`REFER` dari scorecard/matrix, serta *historical portfolio backtesting* read-only (`POST /policy-versions/{id}/backtest`) dengan semaphore konkurensi terbatas, rate limiter khusus, batas k-anonymity (`>= 20`), validasi kesesuaian produk, audit event `POLICY_BACKTEST_EXECUTED`, dan confusion matrix transisi 3×3. [ADR 0032](docs/adr/0032-phase-3-differentiator-features.md) |
| **Integritas data** | Satu batas transaksi per operasi bisnis (dengan resolusi & kompilasi kebijakan di luar lock DB), persistensi run+trace lewat satu writable CTE, kueri daftar bebas N+1 (`LATERAL`/`ANY($1::uuid[])`), keyset cursor pagination + rollover arsip partisi bulanan (`./artisan riskforge:archive --before=YYYY-MM-DD`), constraint dan trigger database yang mencerminkan aturan domain (termasuk maker-checker pembuat draft & transisi otomatis `SUPERSEDED`), tes konkurensi dengan `-race`, serta 3 target fuzz Go native. |
| **Operasional** | Readiness menjadi `503` saat SIGTERM, server HTTP menyelesaikan request lalu `DBShutdownRunner` menutup pool `*sql.DB` secara bersih; `HEALTHCHECK` di dalam binary; bootstrap admin awal idempoten (`./artisan riskforge:bootstrap-admin`); pool dan batas waktu query DB dicek saat start; image runtime distroless (`gcr.io/distroless/static-debian12`, `USER 65532:65532`, tanpa shell, log JSON ke stdout) dan `compose.yaml` non-root tanpa `CAP_DAC_OVERRIDE`; CI GitHub Actions SHA-pinned (`golangci-lint`/`gosec`, coverage gate, black-box security probe) serta rilis GHCR bergerbang CI dengan scan digest Trivy, SPDX SBOM, dan tanda tangan keyless Cosign. [VERIFICATION.md](docs/VERIFICATION.md), [ADR 0031](docs/adr/0031-phase-2-hardening-and-performance.md) |
| **Observabilitas** | Log JSON terstruktur per jenis (`activity`, `error`, `lifetime`, `query`) dan per modul, dikorelasikan dengan `X-Request-ID` dan W3C `traceparent` (`trace_id`/`span_id`), lengkap dengan waktu SQL dan sensor; gauge heap `runtime/metrics` tanpa STW pause dan statistik pool `sql.DBStats` di `/metrics` untuk `ADMIN` atau `METRICS_SCRAPER`. [ADR 0004](docs/adr/0004-structured-logging.md), [ADR 0024](docs/adr/0024-observability-and-rate-limits.md) |
| **Kontrak API** | OpenAPI 3.1 sebagai satu-satunya sumber. Swagger UI (hanya lokal). Koleksi Postman dibuat secara deterministik dengan toolchain yang dipin. Tes membuktikan route, spec, dan koleksi selaras, dan kode yang berjalan menegakkan auth dan izin sesuai spec. [ADR 0005](docs/adr/0005-swagger-ui-and-generated-postman.md) |
| **Proses rekayasa** | Lingkungan Docker Compose sekali pakai untuk setiap run tes (tanpa Go atau PostgreSQL di host), architecture decision record, dan [log verifikasi](docs/VERIFICATION.md) berisi apa yang dijalankan untuk menerima tiap tiket. |

## Batasan yang diketahui

Ditulis di sini supaya tidak perlu ditemukan sendiri. Masing-masing adalah satu baris di [BACKLOG.md](docs/BACKLOG.md).

- **Satu instance.** Rate limit, load shedding, dan cache kebijakan terkompilasi berlaku per proses (ADR 0024, SEC-10).
- **Peran DB least-privilege opt-in di Compose dev.** `database/init/01_roles.sh` dan migrasi `20261216000002_grant_least_privilege_app_role` menyiapkan peran `riskforge_app` (hanya `SELECT`/`INSERT` pada `audit.*` dan `decision.*`, tanpa DDL) bersama profil Compose `migrator` untuk deployment produksi/hardened; stack Compose dev default masih terhubung sebagai pemilik skema agar feature test dapat melakukan truncate tabel (SEC-19).
- **Hanya data sintetis.** `./artisan riskforge:archive --before=YYYY-MM-DD` menangani rollover retensi ke tabel arsip berpartisi, sementara masking/enkripsi PII per kolom masih ditunda (SEC-01).

## Mulai cepat

Prasyarat: Docker Engine dengan Compose v2, dan Bash (Git Bash di Windows).

```sh
./scripts/init-dev-env.sh                                            # secret lokal acak di .env.dev
docker compose -p rf-dev --env-file .env.dev up -d --wait            # API di 127.0.0.1:3000 + PostgreSQL (menunggu sampai sehat)
docker compose -p rf-dev --env-file .env.dev exec -T api ./artisan migrate
docker compose -p rf-dev --env-file .env.dev exec -T api ./artisan db:seed
curl http://127.0.0.1:3000/health/ready                              # {"status":"ok"}
```

Lalu buka <http://127.0.0.1:3000/swagger>, atau ikuti [GETTING_STARTED.md](docs/GETTING_STARTED.md) untuk request terautentikasi pertama.

## Lihat cara kerjanya

Satu perintah membuat stack baru, menjalankan satu cerita dengan pemohon sintetis, lalu menghapus stack itu. Ceritanya mencakup keputusan (approve, refer, reject, input tidak valid), replay idempoten, perubahan kebijakan yang diterbitkan oleh dua approver, keputusan berikutnya dengan kebijakan baru, jejak audit, dan metrics.

```sh
./scripts/demo.sh --project rf-live-demo
```

Cuplikan output dari eksekusi nyata (output 12 langkah lengkap ada di [DEMO.md](docs/DEMO.md)):

```text
-> POST /decisions/evaluate (approve-example.json)
   final_decision: APPROVE | risk_grade: A | total_score: 685.00
-> POST /decisions/evaluate (invalid-null-income.json)
   HTTP 422 INPUT_VALIDATION_ERROR (tidak pernah disamarkan sebagai REJECT bisnis)
-> POST /decisions/evaluate (Idempotency-Key yang sama)
   Idempotent-Replayed: true (decision_id identik, tanpa evaluasi ulang)
-> POST /policies/{policy}/clone -> PUT rac-rules (usia minimum 21 -> 30)
-> POST /policy-versions/{draft}/simulate
   final_decision: REJECT | stored: false (produksi tetap APPROVE)
-> POST /policy-versions/{draft}/submit -> approval 2 tahap (RISK_LEAD -> HEAD_OF_RISK)
   status: APPROVED -> publikasi atomik v2 ACTIVE, v1 ARCHIVED
-> POST /decisions/evaluate (pemohon sama, key baru)
   final_decision: REJECT | reason_codes: ["AGE_BELOW_MINIMUM"]
-> GET /audit/events?aggregate_type=APPROVAL_REQUEST
   OPENED -> ACTION(RISK_LEAD) -> ACTION(HEAD_OF_RISK) -> PUBLISHED -> CLOSED
```

## Pengujian

| Apa | Perintah | Panduan |
|---|---|---|
| Semua tes (gofmt, vet, `-race`, tes konkurensi diulang) | `./scripts/test.sh` | [TESTING.md](docs/TESTING.md) |
| Seluruh API end to end (130 pemeriksaan, happy dan unhappy flow) | `./scripts/e2e.sh --project rf-live-e2e` | [SCRIPTS.md](docs/SCRIPTS.md) |
| Baseline performa | `./scripts/benchmark.sh` | [BENCHMARK.md](docs/BENCHMARK.md) |
| Uji stres (overload, database dijeda, pemulihan, soak, badai login) | `./scripts/stress.sh` | [STRESS.md](docs/STRESS.md) |
| Uji keamanan black-box (124 pemeriksaan) | `./scripts/security-check.sh --project rf-live-sec` | [SECURITY_TESTING.md](docs/SECURITY_TESTING.md) |
| Gerbang skrip CI inti di mesin sendiri (lihat [CI.md](docs/CI.md) untuk `lint`, `coverage`, `security`) | `./scripts/ci.sh` | [CI.md](docs/CI.md) |

## Teknologi

Go 1.26 · Goravel v1.18 · Fiber (lewat `goravel/fiber`) · PostgreSQL 18 · JWT (HS256) · bcrypt · OpenAPI 3.1 · Swagger UI 5 · Postman / Newman · Docker Compose · testify

## API

62 operasi. Jelajahi [Referensi API Redoc interaktif](https://lathief.github.io/RiskForge/) (diterbitkan otomatis oleh `.github/workflows/pages.yml`), periksa kontrak tunggal di [api/openapi/openapi.yaml](api/openapi/openapi.yaml), salin contoh `curl` nyata di [API_EXAMPLES.md](docs/API_EXAMPLES.md), atau impor koleksi Postman hasil generate di [api/postman/](api/postman/).

| Area | Path | Siapa |
|---|---|---|
| Health dan metrics | `/health/live`, `/health/ready`, `/metrics` | Publik; `/metrics`: `ADMIN` atau `METRICS_SCRAPER` |
| Auth | `/api/v1/auth/login`, `/api/v1/auth/refresh`, `/api/v1/auth/logout`, `/api/v1/auth/me` | `login` dan `refresh` publik; `logout` dan `me` semua pemanggil terautentikasi |
| User dan API client | `/api/v1/users` (dengan `roles`, `approval-scopes`), `/api/v1/api-clients` (dengan `products`, `rotate-key`, `revoke`) | `ADMIN` (`user:manage`) |
| Katalog dan dictionary | `/api/v1/products`, `/api/v1/dictionary/variables` | Baca: admin, analyst, approver, auditor; tulis: admin (produk), admin dan analyst (dictionary) |
| Konfigurasi kebijakan | `/api/v1/policies`, `/api/v1/policy-versions/{id}` dengan `rac-rules`, `scorecard`, `decision-matrix`, `test-cases`, `validate`, `simulate`, `backtest`, `diff`, `submit` | Analyst menulis, simulasi, backtest, dan submit; approver dan auditor membaca |
| Persetujuan | `/api/v1/approval-workflows`, `/api/v1/approval-requests` dengan `review` dan `actions` | Admin mengatur workflow; approver bertindak pada tahap aktif |
| Keputusan | `/api/v1/decisions/evaluate`, `/api/v1/decisions`, `/api/v1/decisions/{id}` | API consumer / client `X-API-Key` terlingkup mengevaluasi dan membaca produk yang diizinkan; auditor membaca semua |
| Audit | `/api/v1/audit/events`, `/api/v1/audit/decisions` | Auditor |

Setiap route kecuali `/health/*` dapat menjawab `503 SERVICE_BUSY` dengan `Retry-After: 1` bila proses sudah menangani `HTTP_MAX_IN_FLIGHT` request (bawaan 64).

## Dokumentasi

Seluruh dokumentasi ditulis dalam bahasa Inggris. Desain, ADR, dan panduan pengembangan awalnya ditulis dalam bahasa Indonesia dan diterjemahkan di DOC-002; hanya `README.id.md` yang tetap berbahasa Indonesia.

| Panduan | Isi |
|---|---|
| [GETTING_STARTED.md](docs/GETTING_STARTED.md) | Dari clone sampai panggilan API pertama, tes, reset, dan pemecahan masalah. |
| [ARCHITECTURE.md](docs/ARCHITECTURE.md) | Diagram, batas modul, siklus hidup request, transaksi. |
| [DOMAIN_GUIDE.md](docs/DOMAIN_GUIDE.md) | Konsep kredit: produk, RAC, scorecard, decision matrix, kebijakan, persetujuan. |
| [DECISION_ENGINE.md](docs/DECISION_ENGINE.md) | Perilaku mesin keputusan: pipeline, urutan prioritas, kasus tepi. |
| [API_EXAMPLES.md](docs/API_EXAMPLES.md) | Panggilan `curl` dengan respons dan error hasil tangkapan nyata. |
| [DEMO.md](docs/DEMO.md) | Satu cerita end-to-end pada stack baru dengan output nyata. |
| [TESTING.md](docs/TESTING.md), [COVERAGE.md](docs/COVERAGE.md) | Cara tes disusun, apa yang dibuktikan tiap suite, dan cakupan statement. |
| [CI.md](docs/CI.md), [SCRIPTS.md](docs/SCRIPTS.md) | Pipeline, gerbang yang sama di mesin sendiri, dan setiap skrip. |
| [STRESS.md](docs/STRESS.md), [SECURITY_TESTING.md](docs/SECURITY_TESTING.md), [BENCHMARK.md](docs/BENCHMARK.md) | Overload dan pemulihan, di mana tiap sifat keamanan diuji, dan baseline performa. |
| [BACKLOG.md](docs/BACKLOG.md), [VERIFICATION.md](docs/VERIFICATION.md), [CHANGELOG.md](CHANGELOG.md) | Temuan yang belum dikerjakan, bukti verifikasi tiap tiket, dan catatan perubahan rilis/fase. |
| [docs/README.md](docs/README.md) | Indeks dokumentasi dan isi setiap folder. |
| [docs/adr/](docs/adr/), [SYSTEM_DESIGN.md](SYSTEM_DESIGN.md) | Architecture Decision Record dan spesifikasi desain lengkap. |
| [DEVELOPMENT.md](docs/DEVELOPMENT.md) | Perintah dan konvensi persis untuk pengembang dan AI coding assistant. |

## Cara proyek ini dibuat

Proyek ini dikembangkan dengan bantuan AI coding assistant, di bawah aturan `SYSTEM_DESIGN.md` bagian 0: satu tiket pada satu waktu, masing-masing dengan acceptance criteria, tes, ADR bila ada keputusan, review, dan perintah yang dijalankan dicatat di [VERIFICATION.md](docs/VERIFICATION.md). Rujukan perintah yang dipakai untuk pekerjaan itu, oleh orang maupun assistant, ada di [DEVELOPMENT.md](docs/DEVELOPMENT.md).

## Roadmap

| Milestone | Cakupan | Status |
|---|---|---|
| M1 Fondasi | Bootstrap, PostgreSQL, identitas dan RBAC, katalog produk | Selesai |
| Hardening, LOG-001, DX-001, DOC-001 | Tiga putaran review, log terstruktur, Swagger dan Postman, panduan | Selesai |
| M2 Konfigurasi kebijakan | Data dictionary, draft kebijakan berversi, RAC, scorecard, validasi matrix | Selesai (RF-005 sampai RF-010) |
| M3 Mesin keputusan | Fitur, evaluasi RAC, scorecard, dan matrix, Decision API yang idempoten, cache kebijakan terkompilasi | Selesai (RF-011 sampai RF-016) |
| M4 Tata kelola | Simulator, persetujuan bertingkat, publikasi atomik, diff dan review kebijakan | Selesai (RF-017 sampai RF-021, PR #8 dan #9) |
| M5 Hardening | Pencarian audit, metrics, rate limit, CI/CD, benchmark, demo, uji stres dan keamanan | Selesai (RF-022 sampai RF-026 dan validasi milestone, PR #10) |
| OPS Operasional | Pengaturan dan TLS database, rotasi log, drain saat shutdown dan healthcheck, pemanggil dalam satu query, scan mingguan dan identitas build, perbaikan OpenSSL | Selesai (OPS-01 sampai OPS-06, PR #17) |
| Fase 1 Polesan | Perbaikan error-mapping approval, pencabutan provider tak terpakai, upgrade README & Mermaid, GitHub Pages Redoc, healthcheck Compose, tag milestone | Selesai (PR #24, PR #25) |
| Fase 2 Hardening & Performa | Dekopel `Evaluate`, batching `LATERAL`/`ANY`, composite index + keyset cursor + partisi arsip, single AST parse, `InFlight` lock-free, `runtime/metrics` + `sql.DBStats`, sharded rate limiter, `DBShutdownRunner`, anti-XFF/CORS lockdown, `METRICS_SCRAPER`, image distroless, CI hardening & rilis GHCR/SBOM/Cosign | Selesai (PR #26, [ADR 0031](docs/adr/0031-phase-2-hardening-and-performance.md)) |
| Fase 3 Fitur Pembeda (`v1.0.0`) | API user/peran/approval-scope dengan SoD, pencabutan JWT/rotasi refresh/lockout, perluasan audit log, API client `X-API-Key` terlingkup, kode alasan adverse action `SCORE_FACTOR_*`, historical portfolio backtesting | Selesai (PR #27, [ADR 0032](docs/adr/0032-phase-3-differentiator-features.md)) |
| Fase 4 Remediasi & Hardening | Lockout atomik, k-anonymity/kesesuaian produk/audit + semaphore backtest, binding JSON opsional fail-closed, guard last-admin advisory lock, guardrail konfigurasi produksi, peran DB `riskforge_app` vs `riskforge_migrator`, CLI `riskforge:bootstrap-admin` & `riskforge:archive`, W3C `traceparent`, CI SHA-pinned + gerbang Trivy rilis, target fuzz Go native, [ADR 0033](docs/adr/0033-cross-schema-read-join-boundary.md) | Selesai (`feat/phase-4-hardening-remediation`) |
| Berikutnya | Shared state multi-instance (Redis rate limit / invalidasi kebijakan), masking PII per kolom, uji backup/restore | Direncanakan; lihat [BACKLOG.md](docs/BACKLOG.md) |

Rincian per tiket ada di `SYSTEM_DESIGN.md` bagian 18; batasan yang ditemukan di tiap milestone ada di [M2_NOTES.md](docs/M2_NOTES.md) sampai [M5_NOTES.md](docs/M5_NOTES.md).

## Lisensi

[MIT](LICENSE). Sebagian berasal dari scaffold aplikasi Goravel (MIT).
