// Checks a Newman JSON report produced by scripts/smoke-postman.sh.
// Expectations for a read-only token (demo_auditor):
//   public requests (noauth)           -> 200
//   POST /api/v1/auth/login            -> 401 (placeholder password)
//   POST /api/v1/auth/refresh          -> 401 (placeholder refresh token)
//   POST /api/v1/auth/logout           -> 204 (allowed for any caller; run last so the token stays valid)
//   protected GET                      -> 200
//   GET /api/v1/decisions/{id}         -> 404 (placeholder id; proves routing and authorization)
//   GET /api/v1/approval-requests/{id} -> 404 (placeholder id, same reason)
//   GET /metrics                       -> 403 (metrics:read belongs to admin/scraper, not auditor)
//   GET /api/v1/users*, /api-clients*  -> 403 (user:manage belongs to admin, not auditor)
//   other protected POST/PUT/PATCH/DEL -> 403 (no write permission, so nothing is changed)
// Any other status, or a transport error, fails the run.
"use strict";

const fs = require("fs");

const report = JSON.parse(fs.readFileSync(process.argv[2], "utf8"));
const executions = report.run.executions || [];
let failures = 0;

for (const ex of executions) {
  const req = ex.item.request;
  const name = `${req.method} ${ex.item.name}`;
  if (ex.requestError || !ex.response) {
    console.log(`FAIL ${name}: ${ex.requestError ? ex.requestError.message : "no response"}`);
    failures++;
    continue;
  }
  const code = ex.response.code;
  const isPublic = req.auth && req.auth.type === "noauth";
  const isWrite = ["POST", "PUT", "PATCH", "DELETE"].includes(req.method);
  const path = "/" + (req.url.path || []).join("/");
  let expected;
  // The saved login and refresh examples carry placeholder credentials, never real secrets,
  // so both routes must answer 401.
  if (path === "/api/v1/auth/login" || path === "/api/v1/auth/refresh") expected = 401;
  // Any authenticated caller may revoke their own session; smoke-postman.sh runs logout last.
  else if (path === "/api/v1/auth/logout") expected = 204;
  else if (isPublic) expected = 200;
  // GET /decisions/{decision_id} runs with a placeholder id (the run is read-only, so it never
  // creates a decision): the auditor is allowed, and the answer is 404 DECISION_NOT_FOUND.
  else if (!isWrite && path.startsWith("/api/v1/decisions/")) expected = 404;
  // GET /approval-requests/{request_id} runs with a placeholder id too: seeding opens no
  // approval request, and the read-only auditor cannot submit one (RF-019).
  else if (!isWrite && path.startsWith("/api/v1/approval-requests/")) expected = 404;
  // GET /metrics needs metrics:read and /users* / /api-clients* need user:manage; the auditor lacks both.
  else if (
    path === "/metrics" ||
    path === "/api/v1/users" ||
    path.startsWith("/api/v1/users/") ||
    path === "/api/v1/api-clients" ||
    path.startsWith("/api/v1/api-clients/")
  ) expected = 403;
  else if (isWrite) expected = 403;
  else expected = 200;

  const ok = code === expected;
  console.log(`${ok ? "ok  " : "FAIL"} ${String(code).padEnd(3)} ${name}${ok ? "" : ` (expected ${expected})`}`);
  if (!ok) failures++;
}

if (executions.length === 0) {
  console.log("FAIL no requests executed");
  failures++;
}
console.log(`postman smoke: ${executions.length - failures}/${executions.length} requests as expected`);
process.exit(failures === 0 ? 0 : 1);
