# Retro

## Phase 0 — Foundation (2026-11-27)
- **Intended vs actual:** as planned. Config, migrations, time model, security master, raw store and money all landed in one pass. Tests: 6 packages green on the first run. Two mutation checks failed as expected (UTC parsing; dropping the ticker-reuse trigger).
- **Surprise:** an unknown YAML key aborts decoding before field validation runs. A config with a typo *and* a bad value reports only the typo. Accepted for now, because the second run reports the rest.
- **Change next time:** nothing yet. Phase 1 will be the first contact with real NSE files, and that's where the assumptions get tested (bhavcopy formats, ISIN columns, holidays).
- **Decisions that mattered most:** time stored as integers in a fixed IST zone; dated identity enforced by triggers.
- **Not handled yet:** no fetching; trading-holiday calendar; the other NSE timestamp layouts (added when seen in real files); orphan files left by a crash between write and register (reported by `raw verify`, never deleted).
