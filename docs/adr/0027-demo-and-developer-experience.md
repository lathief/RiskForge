# ADR 0027: A repeatable demo, synthetic fixtures, and developer documentation

- Status: Accepted
- Date: 2026-11-24
- Ticket: RF-026 (`SYSTEM_DESIGN.md` section 17 gate M5, 18, 20)

## Context

The M5 gate asks for an end-to-end demo that can be reproduced from a new Compose project with a new database. The existing documents (`docs/API_EXAMPLES.md`, `docs/GETTING_STARTED.md`) explain one endpoint per section, but there is no single story from start to end, and hand-written examples can become stale without anyone knowing. `scripts/e2e.sh` already runs the full flow, but it is a check (130 lines of `ok`), not an explanation.

## Decision

1. **The demo is a script that checks itself.** `scripts/demo.sh` runs twelve steps (log in with six roles, the active policy, five applicants, an idempotency replay, a stricter policy draft, simulation, diff, submit, two approval tiers, the next decision, audit, metrics). Each step prints the request and the important fields of the real response, and stops with exit code 1 if a response differs from what the story expects. The output in `docs/DEMO.md` is the result of one run, not hand-written text.
2. **A throwaway project.** `--project rf-live-<name>` creates a new stack on port 3300, migrates, seeds, runs the story, and removes that project with `down -v`. The name must start with `rf-test-` or `rf-live-`, the same as `e2e.sh`. Without `--project` the script changes the data of the target stack and a second run does not start from the same state (the policy already uses age 30), so the document and the script say so.
3. **Synthetic fixtures in `scripts/demo/applications/*.json`.** Five files, each a full body for `POST /decisions/evaluate`: the worked example of the design (section 20.4), REFER because of SLIK, REJECT because of age, REJECT because of blacklist, and invalid input. The expected result is checked in two places: `demo.sh` on a real stack and the test `TestDemoFixturesGetTheirDocumentedOutcome` on every pull request, so a change to the seed policy or the dictionary cannot break the demo unnoticed.
4. **No `jq`.** The script uses only `curl`, `grep`, and `sed`, like `e2e.sh`, so there is no new prerequisite on the developer machine. The price: fields are extracted with text patterns, not a JSON parser (TST-07 applies here too).
5. **Diagrams and README follow the code.** The README gets a "See it work" section, an updated status and roadmap, and a link to `docs/DEMO.md`. `docs/ARCHITECTURE.md` gets a diagram from a change to a verified release (the CI gate), and the "planned" marker for audit search is removed because it now exists. The new Mermaid diagram cannot be rendered here (the `mermaid-cli` image cannot be downloaded). The syntax is simple and labels that contain a colon are quoted.
6. **No screenshots.** The ticket mentions "screenshots/API sample output". What is provided is real API output. A Swagger UI screenshot needs a browser, and an image file would go stale with every spec change without any check.

## Consequences

- A new person can run the demo with one command after `init-dev-env.sh`. The first run is slow (compilation) and needs network access to pull images.
- `docs/DEMO.md` must be regenerated when the output changes. There is no automatic check that the document equals the script output. What is checked is that the script passes (run manually, not yet a CI gate) and that the fixtures get the right result (tests, in CI).
- Adding `demo.sh` as a CI gate would add one new stack per run. This is not done because `e2e.sh` already proves the same flow and the time cost is not worth it.
