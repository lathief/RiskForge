# ADR 0017: Compiled policy cache
- Status: Accepted
- Date: 2026-11-28
- Ticket: RF-016 (`SYSTEM_DESIGN.md` section 9.3, 10.6)

## Context
Up to RF-015, every decision read the full active version row with its snapshot, verified the checksum, parsed the JSON, and compiled the RAC expressions. Section 10.6 says otherwise. The cache is keyed by `policy_version_id` + checksum (an immutable key). The active version pointer is read from PostgreSQL for every decision (a small indexed query), and the compiled policy comes from the cache. On a miss, the policy is loaded and compiled from the database and put in the cache in a concurrency-safe way. A publish does not cancel evaluations that are already running. There is no Redis and no complex invalidation on a single instance.

## Decision
1. **Two steps per decision.** `PolicyService.ActiveReference` reads the pointer (product, then a join over binding, version, and package, without the snapshot column) and returns `ActiveRef{VersionID, Number, Status, Checksum, ...}`. `PolicyResolver` uses `(VersionID, Checksum)` as the cache key. Only on a miss does `PolicyService.LoadActiveSnapshot` read the version row. The resolver then verifies the checksum, parses (`ParseSnapshot`), compiles (`CompilePolicy`), and builds `resolvedPolicy`. `ActiveVersion` (RF-014) is removed because nothing uses it anymore.
2. **No invalidation.** A frozen version does not change, and a publish points the binding to another version, which means another key. The pointer is read on every decision, so a publish, a binding revocation, or an inactive product is visible to the next decision with no extra step. Entries for old versions stay valid for replays, runs already in progress, and manual rollback of a binding.
3. **The key includes the checksum.** The version id is enough when the row never changes. The checksum in the key makes it impossible to serve a different snapshot under an old key. `LoadActiveSnapshot` rejects a row whose checksum differs from the reference, and a snapshot that does not match its checksum.
4. **Single-flight.** Concurrent misses for one key share one load. The loader (leader) runs in the goroutine of the first caller, with that caller's context and transaction, because reads use the request transaction. Other goroutines wait on `done`. If the leader fails because its own context ended (timeout or cancellation) while a waiter's context is still alive, the waiter takes over and loads for itself. This way one cancelled request does not fail the others. A waiter whose own context ends stops waiting. Cleanup of `inflight` and `close(done)` run in a `defer`, so a panic in the loader does not leave waiters hanging.
5. **What is stored.** The compiled policy, and also errors that are deterministic for that version (`ErrPolicyConfiguration`: unsupported snapshot format, policy that cannot be compiled). A broken version therefore costs one load, not one per request. Without this, one broken version would amplify CPU use for any client. Temporary failures (database, cancelled context, checksum mismatch) are not stored.
6. **Size limit.** LRU with 64 entries (`DefaultCacheEntries`). The only keys that can be requested are versions that were once published, so this limit only protects memory. An evicted entry is loaded again when it is requested again.
7. **Placement and concurrency safety.** The cache lives in the `decision/infrastructure` adapter, not in the domain. `resolvedPolicy` is immutable (dictionary, `CompiledPolicy`, set of known variables) and shared by all requests. `Evaluate` changes neither it nor the applicant map. Statistics (`CacheStats`: hits, misses, loads, waits, entries) are available for tests and, later, metrics (RF-023).
8. **The HTTP contract does not change.** Only the OpenAPI description explains the cache (version 0.13.1). Postman is regenerated and parity passes.

## Rejected alternatives
| Alternative | Reason rejected |
|---|---|
| Cache the active pointer (TTL or invalidation) | Section 10.6 requires reading the pointer on every decision. A TTL makes a publish not immediately visible, and version correctness comes before optimization. |
| `golang.org/x/sync/singleflight` | It adds a dependency for a small function, and it lacks the semantics "the leader uses the caller's context and transaction, and a waiter takes over if the leader is cancelled". |
| Load in a separate goroutine with a context without the transaction | A context that carries the transaction cannot be detached from it with a private key type. The read must go through the request transaction or a new connection. A caller-run leader is simpler and sufficient. |
| Unbounded cache | It grows with every version ever published and never releases entries. |
| Do not store deterministic errors | One broken version makes every request parse the same snapshot again. |
| Cache `PolicyService.ActiveReference` per product | It adds the chance of serving a product that is already inactive. |

## Consequences
- The cost per decision drops from "read snapshot + parse + compile" to "read pointer + memory lookup". Informal measurement on one machine (`BenchmarkResolveAndEvaluate`, without database latency): about 133 µs per decision with a warm cache, against about 571 µs when compiled each time, and 508 against 1438 allocations per operation. This is not a baseline. The documented baseline is RF-024.
- After a process restart the cache is empty. The first decision per version loads once.
- Multiple instances (outside the MVP) each have their own cache. Because keys are immutable and the pointer is read from PostgreSQL, there is no shared state to synchronize (Section 10.6).
- An entry that is evicted and loaded again costs one extra load. It has no effect on correctness.
