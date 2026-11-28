# stockUp — working instructions

`SPEC.md` says *what* to build and which lines we don't cross. This file says *how* and *in what order*. If they conflict, SPEC.md wins on *what* and this file wins on *process*. The evidence behind both lives in `../reports/Long term AI stock picker.md`, with notes in `../research_notes/Long term AI stock picker/`.

stockUp is built from scratch. It is **not** a fork of moatscan. moatscan's JIT lessons and its notes on NSE quirks (`../moatscan/JIT/`) may be linked and learned from. Its code is not copied. See DECISIONS.md.

- Folder `stockUp`, binary `stockup`.
- Module path proposed: `github.com/AnkitSinha0/stockup`. Confirm it before the first commit.

## Stack

| Layer | Choice |
|---|---|
| Phases 0–8 (CLI, fetchers, parsers, store, scoring, backtester, ledger) | Go 1.26 |
| Database | SQLite through `modernc.org/sqlite` (pure Go; this machine has no gcc), STRICT tables |
| Config | YAML (`gopkg.in/yaml.v3`), strict decoding, hashed into every run |
| ML (Phase 9+) | Python 3 venv, used only for LightGBM. Go writes Parquet and Python reads it. That file is the whole interface. |
| Money | Analytics in float64. Ledger cash, costs and tax in int64 paise. |

## Phase plan

Each phase has an exit gate. A phase isn't done until its gate passes on real data.

| # | Phase | Deliverable / exit gate |
|---|---|---|
| 0 ✅ | **Foundation:** CLI skeleton, strict config plus hash, SQLite plus migrations, time model, security master schema, raw-file registry | Done 2026-11-27. Packages: `internal/{config,pit,security,raw,money,store}`, migration 0001, commands `config check` / `migrate` / `raw verify`. All 6 packages pass, plus 2 mutation checks. |
| 1 ✅ | **Prices:** NSE bhavcopy fetch and parse, both legacy and UDiFF formats; securities built from bhavcopy rows | Done 2026-11-28. Packages `internal/{fetch,bhav,prices,pricesync}`, migration 0002, commands `fetch prices` / `prices status` / `prices show`, Lesson 13, daily 20:00 scheduled task. Gate: 5,433 days from 2005-01-03 to 2026-11-27, 8.7 M rows, a re-run sends 0 requests, `raw verify` clean. |
| 2 🔶 | **Corporate actions and returns:** split/bonus/dividend factors, delisted final returns, Nifty 50/500 TRI | Adjusted returns pass spot checks against TRI and a second source; every delisted symbol resolves. **Built 2026-11-28:** `internal/{bundle,bundlesync,corpact,actions,reflist,rebuild,returns,endings}`, migrations 0003–0007, commands `fetch bundles` / `bundles ingest` / `fetch lists` / `rebuild prices` / `returns build` / `endings build` / `indices names|show`, Lessons 14–15. **Open:** full bundle download (running), lists import, rebuild with rename rule 5, full returns/endings run, TRI import (source to decide with the user). |
| 3 | **Fundamentals:** NSE XBRL fetch and parse, with broadcast time as `available_at` | Matches the published numbers for known companies; every version of a filing is kept |
| 4 | **Point-in-time store and universe:** "as of T" queries; universe rebuilt for each date | An automated leakage test: no join reads `available_at > T` |
| 5 | **Ownership and governance events:** shareholding, pledges, insider trades, auditor exits, ratings | Events dated and linked to `security_id` |
| 6 | **Veto gates and composite score** | Strategy spec frozen and hashed; **monthly score logging starts here** |
| 7 | **Backtester and signal lab:** rank IC, decile spreads, costs and taxes, trial log, Deflated Sharpe | SPEC §1 gate. If it fails, stop, and the answer is the index |
| 8 | **Paper ledger** | ≥ 12 months and ≥ 4 rebalances; go-live criteria met |
| 9 | **ML challenger** (Python LightGBM, rank model plus loser classifier) | Beats the composite in shadow mode for ≥ 12 months, counting every trial |
| 10 | **Events and text layer** (LLM extraction from filings and concalls) | Evaluated only on dates after the model's training cutoff |
| 11 | **Live, small** (10–25% of capital, manual orders) | Live vs paper shortfall within budget |

## Rules

- No magic numbers in code. Thresholds live in `config/`.
- `data/raw/` is read-only to the program. Everything else can be rebuilt from it.
- Every fact carries `period`, `available_at` and `ingested_at`. Code reads facts only through as-of queries.
- Nothing joins on a symbol, ISIN or name without a date.
- "Not reported" is NULL, never 0.
- Fetch politely: at least 3 s between requests, stop on 403, check the cache first.
- `data/` and `*.db` are never committed.
- Comments explain finance concepts in plain language, because the user is new to markets.
- Go is edited only with the Edit/Write tools; Python in a heredoc breaks `\n` escapes.

## Engineering decisions workflow

Follow `../Engineering_Decisions_WorkFlow.md`:
- `DECISIONS.md`: write entries as decisions are made, each with a "Would flip if" line.
- `RETRO.md`: at phase boundaries, including "Predictions I got wrong".

## Docs: market lessons only (no JIT for this project)

The user decided on 2026-11-27 that stockUp has **no JIT engineering docs**: no phase briefs, no predict files, no PhaseX.md, no INDEX.md, and no stopping for "go". I build phase by phase and report results.

The only teaching docs are **stock-market lessons** in `Market/`. The user is new to investing. Each lesson is written *before* the code that needs it, never all at once, and is about one screen long. Each lesson has five parts:
1. The idea in plain words
2. A worked ₹ example (numbers labelled illustrative unless cited)
3. How stockUp uses it
4. The beginner mistake
5. Three self-check questions with `<details>` answers

The curriculum order is in `Market/README.md`. Lessons 01–11 were moved over from moatscan and rewritten for stockUp on 2026-11-27, so stockUp's `Market/` folder stands on its own. When a design choice changes something a lesson says, update that lesson's "How stockUp uses this" section in the same change.

`Market/GLOSSARY.md` is a short A–Z of every stock term the code or the lessons use, each in one or two plain lines with a link to its lesson. A term is added when it first appears.

## Environment notes

- No gcc on this machine, so the SQLite driver is the pure-Go modernc one and `go test -race` isn't available.
- NSE blocks some cloud IP ranges, so run fetches from home.
