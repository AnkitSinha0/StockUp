# stockUp — product spec

This spec turns the research report `../reports/Long term AI stock picker.md` (2026-11-27) into something to build. The report holds the evidence and sources; this file holds *what* to build and the lines we don't cross. `CLAUDE.md` holds *how* and *in what order*.

**Not investment advice.** stockUp advises one person. That person decides, and places any order by hand.

---

## 0. What it is

stockUp is a long-term stock-selection engine for NSE stocks. A position is held for months to years. The engine works in this order:

1. **Refuse likely losers.** These are governance, accounting and distress red flags. Most of the Indian evidence for avoiding permanent loss points here.
2. **Rank the rest** on one combined score: value, quality, momentum and low volatility.
3. **Build a portfolio** of 20–30 names with caps, rebalanced quarterly.
4. **Prove the plumbing** on a fake-money paper ledger for at least 12 months before any real money.
5. **Later, let challengers compete:** an ML model, and features extracted from filing text. A challenger replaces the champion only by beating it in shadow mode.

The engine's job is to avoid permanent loss first. A small edge on top of that is a bonus, not the premise.

## 1. What counts as success (decided now, before any results exist)

| Stage | Success means | Not success |
|---|---|---|
| Data | An automated test proves no query ever reads a fact before its `available_at`. Delisted stocks are present with their final returns. | "The numbers look right" |
| Backtest (Phase 7) | The portfolio beats **Nifty 500 TRI net of costs and taxes** at t ≥ 2 (aim for 3), in **both halves** of the sample, **and** beats the matching NSE factor index (e.g. Nifty200 Momentum 30, Nifty500 Value 50) on identical rules | Beating the price index, or beating it only in one lucky period |
| If the backtest fails | stockUp's output becomes "buy the index fund", **which counts as a valid result** | Tuning until it passes |
| Paper (Phase 8) | ≥ 12 months and ≥ 4 rebalances. Gap vs a replay of the same period under 1%/year. Zero human overrides acted on. | Paper returns beating the market (statistically meaningless in 1–2 years; Sharpe 0.5 needs ≈ 11 years to prove) |
| Live (Phase 11) | Live vs paper shortfall stays within budget at 10–25% of intended capital | Going all in |

## 2. Hard boundaries

1. **No automated orders.** stockUp never calls a broker *order* API. Read-only market-data APIs are fine. This keeps SEBI's retail algo framework (in force from 1 Apr 2026) out of scope.
2. **Long only.** No leverage, F&O, short selling or intraday trading.
3. **Picks stay private.** Current picks and the model portfolio are never published. Since 16 Dec 2024, sharing them for any benefit needs SEBI Research Analyst registration. A public repo may contain code, methodology and backtests that end ≥ 3 months before publication.
4. **Raw exchange data is never redistributed.** `data/` is never committed.
5. **Fetch politely.** At least 3 s between requests, stop on 403, check the cache before every download, run from a residential connection.
6. **Raw files are immutable.** Everything downstream can be rebuilt from `data/raw/`.
7. **LLMs never pick stocks.** They only extract dated facts, and every label carries a quote that appears word for word in the source.
8. **Rules are pre-registered.** Each strategy version is hashed. Every score, order and fill records the hash that produced it.

## 3. Data, all official, all free

| Data | Source | History | Used for |
|---|---|---|---|
| Daily prices, volume, delivery | NSE bhavcopy (legacy format, and CM-UDiFF from 2024-07-08) | Decades | Returns, momentum, volatility, liquidity, universe |
| Corporate actions | NSE corporate actions | Decades | Split, bonus and dividend adjustment |
| Delisted / suspended companies | NSE lists + bhavcopy gaps | Decades | Final returns (survivorship) |
| Benchmark | Nifty 50 / Nifty 500 **TRI** (niftyindices.com) | 1995+ / 2005+ | Benchmark, never the price index |
| Financial results | NSE XBRL filings, with broadcast time | Sep 2018+ | Fundamentals, point-in-time |
| Shareholding, pledges, insider trades | NSE/BSE disclosures | Varies | Veto gates, insider tilt |
| Announcements | NSE announcements (auditor exits, ratings, SEBI orders, QIPs) | Varies | Events layer |
| Factor history | IIMA Indian Fama-French-Momentum library | 1993+ | Checking that a factor premium exists in India at all |

Screener.in is **not** a data source. See DECISIONS.md (2026-11-27).

## 4. Time model

Every stored fact has three times:

- **`period`**: what the fact describes, e.g. quarter ending 2026-09-30.
- **`available_at`**: when the public could first know it, e.g. the exchange broadcast time.
- **`ingested_at`**: when stockUp saved it.

A query "as of T" sees only facts with `available_at ≤ T`. A correction is a new version with its own `available_at`; it never overwrites the old one.

## 5. Identity

A security is an internal `security_id`. Symbol, ISIN, BSE code and name are **dated attributes**: valid from one date to another. Nothing joins on a symbol, ISIN or name string without a date.

## 6. Engine layers

1. **Universe per date.** Roughly the top 500 by market cap or traded value **on that date**, rebuilt from bhavcopy, with a liquidity floor. Never today's index list.
2. **Veto gates.** A company is excluded if any of these hold:
   - Piotroski F-score ≤ 2–3
   - Altman Z″ in the distress zone
   - Beneish M-score > −1.78
   - It is in the worst decile of 6-year cumulative CFO / EBITDA
   - Its promoter pledge is rising
   - Its auditor resigned
   - It has diluted shares repeatedly
   - It is a financial (the rules for financials come later)
3. **Composite score.** Sector-relative z-scores combined into one score:
   - Value: EV/EBIT, E/P, CF/P.
   - Quality: multi-year ROCE level and stability, cash conversion, leverage.
   - Momentum: 12-month return, skipping the latest month.
   - Low volatility.
4. **ML challenger** (later). LightGBM rank model plus a classifier that flags likely losers. It must beat the composite in shadow mode.
5. **Events.** Macro headlines never change how much of the portfolio is in stocks. Company events map to actions through the table in report §"Headlines should move fundamentals". A news-driven sell waits 48 h, unless a governance filing confirms the problem.

## 7. Portfolio defaults (all values live in config)

- 20–30 names, equal weight or a mild score tilt.
- Caps: ≤ 10% per stock, ≤ 30% per sector, small and micro caps ≤ 30–40% combined.
- Rebalance quarterly; recheck risk flags monthly.
- Buy at top-20 rank; sell only below rank 40–50.
- 12 months is a soft minimum hold on winners, because of the STCG 20% vs LTCG 12.5% tax gap.
- Sell when the investment thesis breaks, never because of the price alone. A −35% move triggers a re-score, not a sale.

## 8. Paper ledger

- **Append-only and hash-chained.**
- **Fills:** next day's open, no buys at the upper circuit, no sells at the lower circuit, each fill capped at 10% of that day's traded value.
- **Costs:** exact Zerodha charges.
- **Tax:** FIFO lots with STCG/LTCG.
- **Dividends:** credited on the ex-date.
- **Replay:** every month, replay the period with the backtester.
- **Override log:** every urge to override the engine is written down and not acted on.
- **Money:** cash is int64 paise.

## 9. Out of scope for now

BSE-only stocks, banks/NBFCs/insurers, intraday data, options, international markets, a public dashboard, any broker order integration.
