# Retro

## Phase 0 — Foundation (2026-11-27)
- **Intended vs actual:** as planned. Config, migrations, time model, security master, raw store and money all landed in one pass. Tests: 6 packages green on the first run. Two mutation checks failed as expected (UTC parsing; dropping the ticker-reuse trigger).
- **Surprise:** an unknown YAML key aborts decoding before field validation runs. A config with a typo *and* a bad value reports only the typo. Accepted for now, because the second run reports the rest.
- **Change next time:** nothing yet. Phase 1 will be the first contact with real NSE files, and that's where the assumptions get tested (bhavcopy formats, ISIN columns, holidays).
- **Decisions that mattered most:** time stored as integers in a fixed IST zone; dated identity enforced by triggers.
- **Not handled yet:** no fetching; trading-holiday calendar; the other NSE timestamp layouts (added when seen in real files); orphan files left by a crash between write and register (reported by `raw verify`, never deleted).

## Phase 1 — Prices (2026-11-28; code done, full backfill pending)
- **Intended vs actual:** fetch, parse (both formats), the identity rules and the catch-up loop are built and tested against a fake NSE server and against real files. Real runs: 1–12 Jul 2024 (across the format switch) in a scratch database, and 3–14 Jan 2005 in the real data folder. The exit gate ("every trading day 2005 → today; a re-run changes nothing") still needs the roughly 4.6-hour backfill.
- **Surprises:**
  - The DOS-only zip time trap.
  - UDiFF also existing for 5 Jul 2024, which gave a free cross-check.
  - ETFs and rights entitlements sitting inside series EQ.
  - 2005 files were written at about 03:30 the next morning.
  - My first test fixture for DOS-only time was itself wrong: Go's `SetModTime` also writes an extended timestamp. The test caught that, not a bug.
  - A deferred assignment to an unnamed result lost the request count ("0 request(s)" on the real run). Fixed with named results, and a test now checks it.
- **Change next time:** survey real files before writing the identity rules. This time the rights-entitlement kind was found only after the first real run.
- **Decisions that mattered most:** zip-time-as-IST, and the issuer-code identity rule.
- **Not handled yet:** pre-2011 renames and ticker reuse (Phase 2, symbol-change list); split/bonus/dividend adjustment (Phase 2); scheduling (not yet decided).
