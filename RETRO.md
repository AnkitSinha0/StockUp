# Retro

## Phase 0 — Foundation (2026-11-27)
- **Intended vs actual:** as planned. Config, migrations, time model, security master, raw store and money all landed in one pass. Tests: 6 packages green on the first run. Two mutation checks failed as expected (UTC parsing; dropping the ticker-reuse trigger).
- **Surprise:** an unknown YAML key aborts decoding before field validation runs. A config with a typo *and* a bad value reports only the typo. Accepted for now, because the second run reports the rest.
- **Change next time:** nothing yet. Phase 1 will be the first contact with real NSE files, and that's where the assumptions get tested (bhavcopy formats, ISIN columns, holidays).
- **Decisions that mattered most:** time stored as integers in a fixed IST zone; dated identity enforced by triggers.
- **Not handled yet:** no fetching; trading-holiday calendar; the other NSE timestamp layouts (added when seen in real files); orphan files left by a crash between write and register (reported by `raw verify`, never deleted).

## Phase 1 — Prices (2026-11-28; ✅ gate passed)
- **Intended vs actual:** fetch, parse (both formats), the identity rules and the catch-up loop are built and tested against a fake NSE server and against real files.
- **Gate:** the full backfill ran 4 h 48 min in two runs (00:20–05:09). It stopped once, at 2020-07-13, a rebuilt file.
  - 5,433 trading days from 2005-01-03 to 2026-11-27, 334 holiday days checked, 8,712,143 price rows, 0 unreadable rows.
  - 4,253 securities: equity 3,219, fund 396, rights 234, partly paid 4, and 400 unknown (traded only before ISINs appeared in 2011).
  - A re-run sent 0 requests and changed nothing. `raw verify` reported 0 problems.
  - Size: 375 MB of raw zips plus a 1.2 GB database.
  - 22 trading years of 243–252 days each.
- **Predictions I got wrong:**
  - "≈4.6 h": it took 4.8 h.
  - "a few GB" for the database: it's 1.2 GB.
  - I thought the 2011 ISIN transition was the riskiest point. It passed cleanly. What actually broke the run was one file NSE rebuilt in 2020.
- **Surprises:**
  - The missed-session check found 26 weekend sessions (muhurat trading, Budget Saturdays, special Saturday sessions) without a single false alarm.
  - 59 days have rebuilt zips with untrustworthy times. They're handled as estimates; see DECISIONS.
- **Surprises:**
  - The DOS-only zip time trap.
  - UDiFF also existing for 5 Jul 2024, which gave a free cross-check.
  - ETFs and rights entitlements sitting inside series EQ.
  - 2005 files were written at about 03:30 the next morning.
  - My first test fixture for DOS-only time was itself wrong: Go's `SetModTime` also writes an extended timestamp. The test caught that, not a bug.
  - A deferred assignment to an unnamed result lost the request count ("0 request(s)" on the real run). Fixed with named results, and a test now checks it.
- **Change next time:** survey real files before writing the identity rules. This time the rights-entitlement kind was found only after the first real run.
- **Decisions that mattered most:** zip-time-as-IST, and the issuer-code identity rule.
- **Not handled yet:**
  - Pre-2011 renames and ticker reuse (Phase 2, symbol-change list). The 400 "unknown" securities belong here.
  - Split/bonus/dividend adjustment (Phase 2).
  - Scheduling is done: a daily 20:00 Windows task, guarded by the run lock.
