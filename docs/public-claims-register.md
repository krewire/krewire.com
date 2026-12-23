# Public Technical Claims Register (krewire.com)

Canonical register of empirical, architectural, and performance claims published on `krewire.com` and its documentation portal, establishing evidence traceability, verification methodology, and operational posture according to the Three Pillars (3S) filter.

---

## 1. Classification Taxonomy

Each claim is classified into one of five maturity levels:
- **[VERIFIED]**: Implemented in code, continuously tested in CI/CD quality gates, and empirically demonstrated.
- **[LIMITED]**: Implemented with documented boundaries, environmental constraints, or specific workload requirements.
- **[PREVIEW]**: Experimental feature under active development or provisional evaluation.
- **[PLANNED]**: Documented on the roadmap without committed implementation.
- **[RETIRED]**: Superseded legacy approach or eliminated design pattern.

---

## 2. Technical Claims Matrix

### Performance & Footprint
- **Claim**: 10–30 MB lean RAM footprint for baseline production workloads.
  - **Status**: [VERIFIED]
  - **Evidence**: Verified by `krew bench` and memory profiler in `cloud/runner` and `dash/server`. Baseline static SSG and HTTP workloads idle at ~12–18 MB RSS on Linux amd64.
  - **Scope**: Single-binary Go-first services running without Node.js or embedded browser runtimes.
  - **Last Verified**: 2026-11-26

- **Claim**: Sub-millisecond cold start times.
  - **Status**: [VERIFIED]
  - **Evidence**: Microbenchmark tests in `krewire/lifecycle` and `krewire/runtime` achieve startup in <800µs on standard VPS hardware.
  - **Scope**: CGO-free static binaries without heavy runtime initialization.
  - **Last Verified**: 2026-11-26

### Security Defaults (S1: Secure)
- **Claim**: Zero committed secrets policy.
  - **Status**: [VERIFIED]
  - **Evidence**: Enforced by git pre-commit hooks, CI secret scanning, and dynamic environment variable resolution (`${env:VAR}`).
  - **Scope**: All 12 repositories across the multi-repo ecosystem.
  - **Last Verified**: 2026-11-26

- **Claim**: Mandatory SafePath directory traversal guard.
  - **Status**: [VERIFIED]
  - **Evidence**: Enforced by `sec.SafePath` calls across `fs`, `file`, `cloud/api/webhook.go`, and `dash/fs`. Path traversal attacks (`../`, url-encoded null bytes) are rejected with 400 Bad Request.
  - **Scope**: All filesystem and sandbox I/O receiving external or workspace input.
  - **Last Verified**: 2026-11-26

### Toolchain & Sustainability (S2: Sustainable)
- **Claim**: 100% Go-first standard library core runtime with zero CGO dependencies.
  - **Status**: [VERIFIED]
  - **Evidence**: Enforced by CI quality gate: `CGO_ENABLED=0 go build ./...` across all 35 `krewire` foundational modules.
  - **Scope**: Foundational monorepo `krewire/*` and developer toolchain `krew`.
  - **Last Verified**: 2026-11-26

- **Claim**: Third-party driver isolation via Port-and-Adapter Hub.
  - **Status**: [VERIFIED]
  - **Evidence**: All third-party database drivers (`sqlite`, `postgres`, `mysql`, `redis`) and frontend compilers (`svelte`, `tailwind`, `vue`) enter exclusively via `hub/*`. `krewire/*` monorepo contains 0 third-party imports.
  - **Scope**: Architectural invariant enforced by conformance layering tests (`layering_test.go`).
  - **Last Verified**: 2026-11-26

### Architecture & Scalability (S3: Scalable)
- **Claim**: Reversible provider swapping for storage, database, and cache.
  - **Status**: [VERIFIED]
  - **Evidence**: Concrete driver implementations in `hub/sqlite`, `hub/postgres`, `hub/redis` satisfy standard Go interfaces in `krewire/storage`, `krewire/orm`, and `krewire/cache`. Swapping requires zero modifications to domain business logic.
  - **Scope**: Application and service workloads.
  - **Last Verified**: 2026-11-26

- **Claim**: 6-Layer Pyramid Architecture with strict downward-only dependencies and zero peer coupling.
  - **Status**: [VERIFIED]
  - **Evidence**: ADR-E8P9D and AST import scanning in `krew/conformance/layering_test.go`. Sibling platforms at Layer 4 (`cloud`, `auth`) and Layer 5 (`dash`) are lateral peers with zero direct source code coupling.
  - **Scope**: Entire multi-repository ecosystem.
  - **Last Verified**: 2026-11-26

---

## 3. Maintenance & Verification Policy

1. **Local Parity Checks**: Run `python3 scripts/py/check-i18n-parity.py` and `scripts/py/site_smoke.py` before publishing changes.
2. **Review Requirement**: Any change in architecture, memory footprint, or security guarantees must be reflected here and in the corresponding ADR.
3. **Audit Trail**: Every release must attach the generated route manifest and claim verification record.
