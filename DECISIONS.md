# Decisions

## [2026-11-27] Build stockUp from scratch instead of extending moatscan
Why: the research found three biases that make most backtests lie: survivorship, look-ahead and identity errors. moatscan's foundations sit on exactly those three:
- Companies are keyed by a name string.
- Screener's restated history is the base series, and it carries no filing dates.
- The universe is today's Nifty 500 list.

Fixing that means changing the key and time model of every table, which is a rewrite either way. A fresh repo lets the time model (`period` / `available_at` / `ingested_at`) and the dated security master be the first migration rather than a retrofit.

Alternative considered: grow moatscan phase by phase. Rejected: every existing table and metric would need a migration and a re-check. moatscan's lessons and NSE notes stay usable as references.

Would flip if: the new XBRL pipeline turns out to need most of moatscan's context-repair logic verbatim. Even then, port that one package with its tests, not the repo.

## [2026-11-27] Stack: Go + pure-Go SQLite for everything through the paper ledger; Python only for the ML challenger
Why:
- The hard parts of stockUp are correctness problems: parsing, point-in-time joins, corporate-action adjustment, an exact-to-the-paisa ledger. Go's explicit types and errors and its single binary suit those, and the user is learning Go.
- SQLite fits a single-user engine. NSE stocks over 20 years of daily bars come to about 15M price rows, which is fine with indexes.
- The pure-Go driver is required because there's no gcc on this machine.
- Python enters only at Phase 9, because LightGBM and the evaluation libraries live there. Go has no equivalent.
- A Parquet file is the only interface between the two languages, so either side can be swapped.

Alternative considered: all Python (pandas, Qlib). Rejected: the evidence says data hygiene beats model sophistication, and Python's loose typing makes look-ahead bugs easier to write and harder to see.

Alternative considered: DuckDB for analytics. Rejected for now: its Go driver needs cgo.

Would flip if: backtest queries over the price table take minutes rather than seconds even with proper indexes (DuckDB via Python, or Postgres), or gcc gets installed (then DuckDB in Go).

## [2026-11-27] Official exchange data only; no Screener
Why:
- Screener exports carry no filing dates.
- They show the latest restated numbers.
- They cover only surviving companies.
- Their terms allow personal, non-commercial use only.

Each of those defeats the point-in-time requirement. NSE XBRL filings carry broadcast timestamps, and SEBI's December 2024 policy classifies them as freely available for research.

The cost is history: official XBRL starts September 2018, so a clean stock-level backtest covers about 8 years. To check that a factor premium exists in India at all, we use the free IIMA factor library (1993+). We don't pretend 8 years proves more than it does.

Alternative considered: Screener's 10-year history as a "biased prototype" layer, as the report suggests. Rejected for v1, because two data paths double the parsing and reconciliation work for a layer whose results we'd have to discount anyway.

Would flip if: Phase 7 shows 8 years is too short to say anything (e.g. t-statistics never exceed 1 on any factor). Then add the biased layer, clearly tagged, or buy a CMIE Prowess academic license.

## [2026-11-27] Orders are placed by hand; stockUp never touches a broker order API
Why:
- Manual orders keep SEBI's retail algo framework out of scope: no static IP, algo ID or registration.
- A human approves every trade, which matches "the tool advises, the human decides".
- At quarterly rebalancing that is about 10 orders every 3 months, so automating them saves nothing.

Read-only data APIs (Upstox or Fyers for live prices) are allowed.

Alternative considered: OpenAlgo or a Kite order integration for paper-to-live parity. Rejected: there's no benefit at this trading frequency, and it brings regulatory obligations.

Would flip if: rebalancing becomes monthly with 30+ orders, and the manual step itself starts causing fill errors.

## [2026-11-27] Instants are INTEGER Unix seconds (UTC) in SQLite; India time is a fixed +05:30 zone
Why: integers compare and sort correctly in SQL. Text timestamps sort wrongly as soon as two formats or zones get mixed. NSE prints India time without a zone, so `time.Parse` would silently read it as UTC and make every fact 5.5 hours late. That error passes unnoticed and just makes a backtest look slightly worse or better. IST has no daylight saving, so a fixed zone is exact and doesn't depend on the OS time-zone database, which Windows often lacks. Calendar days (period, valid_from) are TEXT 'YYYY-MM-DD', checked with SQLite `date()`.
Alternative considered: RFC 3339 text with offsets. Rejected: comparing in SQL needs every row normalised, and one row without an offset breaks ordering. `time.LoadLocation("Asia/Kolkata")` was also rejected, because it can fail on a machine without tzdata.
Would flip if: we need sub-second ordering (e.g. two filings in the same second where order matters). Then use Unix milliseconds.

## [2026-11-27] An unknown publish time becomes the legal deadline (23:59:59 IST on period end + 45/60 days), flagged as estimated
Why: guessing late costs a little freshness, while guessing early invents skill. The worst legal case is the only assumption that can never leak the future. The `Estimated` flag lets later analysis measure how much of a result rests on estimates. A zero time is rejected (`ErrNoTime`): "unknown" has to be said explicitly.
Alternative considered: period end plus a typical lag (e.g. 30 days). Rejected, because "typical" is a statistic about other companies, and some companies file late every time.
Would flip if: a company is found filing after the deadline (it happens, with penalties). Then the estimate needs a per-company late-filer margin.

## [2026-11-27] Security identity is an internal id; symbols, ISINs, BSE codes and names are dated labels, with overlaps blocked by database triggers
Why: renames, ISIN changes after splits, demergers and ticker reuse all happen on NSE. `Resolve` takes a date and has no form without one. Two overlap rules live in SQLite triggers rather than in Go: one label belongs to one security at a time, and a security has one label of each kind at a time. No future import path can skip them. History is append-only, except that an open label may be closed once. A mutation test confirmed that dropping the ticker-reuse rule fails the test suite.
Alternative considered: ISIN as the primary key, which many practitioners use. Rejected because ISINs change after face-value splits, so one company would become two "securities" at every split.
Would flip if: SQLite trigger maintenance gets painful across many label kinds. Then move the checks to Go plus a unique partial index, keeping the same tests.

## [2026-11-27] Raw files: versioned per (source, key), written once, read-only, never overwritten; identical bytes are stored once
Why: if an exchange re-publishes a corrected file, the backtest must be able to say which bytes it used. The schema rule is (source, logical_key, version) with a sha256; triggers forbid UPDATE and DELETE; files get the read-only attribute; Windows `os.Rename` overwrites silently, so an existence check runs first. Bytes are stored exactly as received, including CRLF. `stockup raw verify` re-hashes everything and reports orphans.
Alternative considered: keep only the latest file per date. Rejected, because it destroys the evidence for any backtest run before the correction.
Would flip if: disk use matters (it won't: a bhavcopy is ~100 KB/day, about 0.5 GB for 20 years).

## [2026-11-27] The rules hash covers only decision-relevant settings, as canonical JSON with a format version
Why: the hash will later stamp every score, order and fill. Comments, key order, data paths and fetch politeness don't change what the engine decides, so they must not change the hash. Hashing the decoded struct (encoding/json, with a fixed field order) instead of the file bytes gives that for free. `rules_format` changes whenever the hashed layout changes, so old and new hashes can't collide. Each hash is stored with its exact canonical text in `rules_snapshots`. Tests prove that four kinds of edit leave the hash alone and that two value changes alter it.
Alternative considered: sha256 of the YAML file. Rejected, because a reworded comment would break the link between a past decision and its rules.
Would flip if: an operational setting starts affecting decisions (e.g. a fetch failure policy that changes which stocks get scored). Then move that setting into the hashed view and bump `rules_format`.

## [2026-11-27] Ledger money is int64 paise, with no float-to-paise function at all
Why: the paper ledger must match broker contract notes to the paisa, across hundreds of trades. Money enters only as text (`ParseRupees`) or as exact integers (`Rupees`). More than 2 decimal places is an error, not a rounding. With no float constructor, the leak is impossible by construction rather than by review. `Float()` exists one way, for analytics.
Alternative considered: `shopspring/decimal`. Rejected: it's a dependency for something that integers already do exactly, at the ₹ scale.
Would flip if: we need fractional paise, e.g. per-share charges below 1 paisa that are only rounded on the contract total. Then use int64 in 1/10000 rupee units, and round at the contract-note boundary.

## [2026-11-28] Bhavcopy format is chosen by date: legacy up to 5 Jul 2024, UDiFF from 8 Jul 2024 (config `prices.udiff_from`)
Why: a survey of real files showed no single format covers the whole history.
- Legacy files exist until 5 Jul 2024 and return 404 afterwards. UDiFF files exist from 5 Jul 2024 onward and return 404 for 2023, 2018 and 2010.
- 5 Jul 2024 exists in both formats and matches row for row (1,906 EQ rows; TCS identical to the paisa). That's a free cross-check of the two parsers.
- Both parsers find columns by header name, not position. A missing required column is a hard error that names the column, so a format change can't silently shift values.
Alternative considered: probing both URLs for every day. Rejected, because it would double the requests to NSE for no information.
Would flip if: NSE back-fills UDiFF files for older years. UDiFF carries ISIN and company name for every day, so it would then be the better source.

## [2026-11-28] A price file's available_at is the zip entry's own timestamp, with DOS-only times read as India time
Why: the zip entry time is when NSE wrote the file, roughly when it became public. Real values: 06:14 the next morning in 2005, 03:30 the next morning in early 2005, 17:33 in 2024, 16:30 in 2026.
- The trap: legacy zips from 2024 carry only an MS-DOS date and time, with no time zone, and Go reports that as UTC. Read literally, "17:33 UTC" moves the file 5.5 hours later. The parser rereads such a wall-clock time as IST. Zips with an extended timestamp are already a real instant and are left alone.
- Sanity window: a time outside [close, close + 5 days] is replaced by a conservative estimate (end of the next calendar day), and the file is flagged `available_estimated`.
- A test covers both zip kinds, and a mutation check showed it fails if the fix is removed.
Alternative considered: a fixed "published at 18:00" rule. Rejected: early files appeared the next morning, so a fixed evening time would let a backtest trade on 2005 prices hours before they existed.
Would flip if: NSE's archive regenerates old zips (their times would jump to the regeneration date). The sanity window would then flag them as estimates rather than trust them.

## [2026-11-28] Identity from bhavcopies: ISIN first, same issuer code means same company, otherwise a reused ticker is a new company
Why: from 2011 onward rows carry an ISIN, which is stable except at face-value splits. A split changes only the ISIN's serial, not its issuer code (INE467B01029 → INE467B01037). So:
- a new ISIN with the same issuer code, under the same symbol, with the old ISIN not trading that day, is the same company;
- a different issuer code is a new company taking over the ticker. The old holder's symbol is closed the day after its last trade.
The real 1–12 July 2024 run found:
- 1 rename (IBREALEST → EMBDL, Indiabulls Real Estate → Equinox India Developments) kept as one security, with unbroken prices;
- 3 split-style ISIN changes (PGEL, REMSONSIND, VERTOZ);
- that week's IPOs (Allied Blenders, Emcure, Bansal Wire) as new securities.
Files before ~2011 have no ISIN. For those years a symbol is matched by name only, and the first ISIN later attaches to that history. The known blind spot is a ticker reused before 2011, or a pre-2011 rename (it would look like a delisting plus a new listing). Phase 2's NSE symbol-change list fixes it.
Alternative considered: keying on NSE's internal instrument id (`FinInstrmId`). Rejected: it exists only in UDiFF files (2024+), so the 20-year history can't use it.
Would flip if: the symbol-change list shows the issuer-code rule merging two different companies. Then require that the symbol-change list confirms each ISIN change.

## [2026-11-28] Weekends are skipped, but a missed weekend session is detected from previous closes; a recent 404 means "not yet", not "holiday"
Why: requesting every Saturday and Sunday since 2005 would cost about 2,250 extra requests (nearly 2 hours at 3 s each) for a handful of special sessions, such as Budget Saturdays and Diwali muhurat trading. Instead, every file's "previous close" column is compared with the last stored closes. If more than half disagree (`missed_session_share`), a session was missed, and the skipped weekend days in between are fetched first. Ordinary corporate actions change only a few stocks' previous closes, so they don't trigger it.
- A 404 for a weekday older than `pending_days` is recorded as `no_file` (a holiday).
- A newer 404 stops the run without recording anything, because NSE may still publish it.
- A 200 that isn't a zip (a block page) stops the run and is never stored.
All of this is tested against a fake NSE server, and mutation checks confirmed the tests catch each rule being removed.
Alternative considered: NSE's holiday-list API. Rejected for now: it's one more unofficial endpoint, and it doesn't list special sessions in advance anyway.
Would flip if: a weekday session is ever missed (impossible with the current loop), or the previous-close check fires falsely on real data, e.g. a market-wide price-band change.

## [2026-11-28] Store every row in series EQ/BE/BZ and classify instruments by ISIN; the stock universe filters later
Why: the "EQ" series isn't only company shares. A real 26 Nov 2026 file had 366 ETF and mutual-fund units (INF…), rights entitlements (INE…20…, e.g. SEPC-RE2) and partly paid shares (IN9…) among 2,782 EQ rows. Securities get a `kind`, which is equity only for INE…01…, and Phase 4's universe will select by kind. Raw rows are all kept, because ETFs are useful later as benchmarks.
- Migration 0002 also relaxes the overlap trigger for company names: two different instruments can share a name, e.g. fully and partly paid shares. Names keep the "one name per security at a time" rule.
Alternative considered: filtering to company shares at ingest. Rejected: information dropped at ingest can't be recovered without re-reading every file, and the ETF prices will be wanted.
Would flip if: storage or query speed suffers (no sign at about 2,200 rows a day).

## [2026-11-28] Files NSE rebuilt later: accept their layout, distrust their zip time
Why: the full backfill met files that NSE rebuilt after the fact. This is the "would flip if" case of the zip-time decision above, and the sanity window handled the time as planned:
- 59 of 5,433 days have a zip time outside close..close+5 days and got the estimated publish time (end of the next day). They include 2024-08-05 → 2024-10-11, all rebuilt on 2024-10-22, and 2026-04-23, rebuilt on 2026-04-29.
- Saturday special sessions (e.g. 2012-01-07) close early, so their file can be written before 15:30 and are also estimated. This is conservative and harmless.
- One file, 2020-07-13, also has a new layout: the CSV inside a same-named folder, no trailing comma, and dates like `13-Jul-20`. The parser now matches the entry's base name (skipping folder entries) and accepts a two-digit year. `ParserVersion` stays 1, because every file accepted before produces the same rows.
Alternative considered: hand-entering the real publish times for those days. Rejected: there's no official record of them, and "end of next day" can only make a backtest late, never early.
Would flip if: Phase 7 shows the one-day delay on those 59 days matters (it shouldn't for a quarterly-rebalanced strategy).

## [2026-11-28] Corporate actions come from NSE's daily PR bundle, not its corporate-actions API
Why: NSE's corporate-actions API only answers with session cookies taken from its homepage, which is scraping past an access control, and stockUp doesn't do that. The daily "PR" bundle (`PRddmmyy.zip`) is a plain public file on the same archive as the price files, and it holds more:
- the `bc` file lists each action with its ex-date for days before and after, so the first bundle that lists it is when the market knew;
- the `pd` file carries NSE's own ex-date flag per stock (`XB` ex-bonus, `XD` ex-dividend...) and the index closes;
- the `mcap` file has market caps (for Phase 4).
The archive starts on 4 Jan 2010 (Dec 2009: 404). Bundles are downloaded only for days the price files say traded, so no request is spent on a holiday.
Alternative considered: BSE's corporate-action API. Rejected for the same reason, and the archive file is more complete.
Would flip if: NSE publishes an official corporate-action history file going back before 2010.

## [2026-11-28] NSE's symbol-change list joins renames into one security, then the price tables are rebuilt from raw
Why: before 2011 the price files have no ISIN, so a rename looked like one company dying and another being born. Of NSE's 1,076 symbol changes, 488 were already joined by the ISIN rule (an independent check of Phase 1) and 203 pre-2011 ones were split in two, each with the old symbol's last day exactly the trading day before the new one's first. Rule 5 joins OLD → NEW when:
- the effective date is within `rename_window_days` (7) of the switch;
- the old symbol isn't trading that day;
- with ISINs on both sides, the issuer codes match.
Renames after years of suspension (6 cases, e.g. INDOSOLAR → WAAREEINDO after insolvency) stay two securities. Joining history after the fact can't be patched into the immutable price rows, so `stockup rebuild prices` replays the whole raw store into a new database with no network. That also proves the "everything rebuilds from raw" rule.
Alternative considered: a link table between old and new securities. Rejected: every later query would have to follow links, and the identity would be split across two places.
Would flip if: a rebuild takes too long to repeat (it reads 5,433 files from disk; no sign of that).

## [2026-11-28] Each split or bonus is checked against the price before it's applied
Why: the notices are typed by hand, and NSE reschedules and withdraws actions. On 2010–11 data, 157 of 168 share-count actions were confirmed by the ex-date's open. The misses had real causes:
- **Rescheduled:** MURLIIND's split notice said 11 Mar, disappeared, and a new notice said 18 Mar, the day the price really fell to a fifth. A notice is *superseded* when a later notice for the same action (same ratio or amount, or identical text if neither states an amount), first listed after it stopped being listed, names an ex-date within 60 days. Matching only on the kind wrongly merged a company's 2nd and 3rd interim dividends (6 of 23 cases in 2010–11).
- **Withdrawn:** MMFSL's split notice vanished a month before its date, and the price never moved. Marked *mismatch*, not applied, flagged.
- **Illiquid:** KWALITY traded once on its bonus day. NSE's own `XB` flag that day confirms a bonus regardless of the price.
- **Unclear:** factors under ×1.1 can't be told from a normal day, so they're applied without a verdict.
Per ex-date and kind of action, the most recently seen notice's wording wins: a later "INT DIV-RS.5" replaces an earlier "INTERIM DIVIDEND" (unknown amounts fell from about 300 notices to 22 adjustments). A dividend above half the price is treated as unknown (a percentage typed as rupees).
Alternative considered: trusting every notice. Rejected: a split applied on the wrong day invents a +400% and a −80% day.
Would flip if: NSE publishes the final ex-date per action in a cleaner form.

## [2026-11-28] Before 2010, splits and bonuses are inferred from prices; dividends are missing
Why: there's no corporate-action file for 2005–2009. Price bands (at most 20% for most stocks) mean a stock can't normally open more than 25% below its previous close. When it does, its open or close lands within ±8% of a standard ratio and both lie within ±25% of it, it's a split or bonus. The first trade of a day can be far off (CAMLIN 2008 opened 15% away and closed within 3%), so either price may match. Tested against 2010–11's real notices (162 actions of ×1.45 or more, demergers included):
- 138 found;
- no false finds (an earlier, open-only version's 4 "extras" were a real bonus our parser had missed and 3 demergers);
- 6 approximate factors on odd ratios (×2 for ×1.78, ×5 for ×6), each wrong on that one day only.
TCS is a hand check: its 1:1 bonuses of July 2006 and June 2009 are both inferred at exactly half the previous close.
×1.5 (a 1:2 bonus) is left out: a real one-third crash looks the same, and a wrongly inferred split would hide a real loss, while a missed one shows up as a flagged jump. Dividends can't be inferred, so 2005–2009 returns leave them out. A backtest over those years understates returns by roughly the dividend yield.
Alternative considered: starting every backtest in 2010. Kept as an option for Phase 7, but 2008 is the one crash in the data, and it's worth keeping with its caveat.
Would flip if: an official pre-2010 corporate-action list turns up (e.g. a file the user downloads from NSE's website).

## [2026-11-28] A demerger day is treated as value-neutral at the open
Why: on a demerger the price falls because holders receive shares of the spun-off company, which list weeks later. Leaving it unadjusted records a fake −66% (DALMIACEM, Sep 2010). The usual market approximation is that the spun-off shares were worth the price drop: a scheme notice plus an open below 75% of the previous close gives a share factor of previous close ÷ open, flagged as an approximation.
Alternative considered: tracking the new company's listing price. Better, but the link between the two companies isn't in NSE's files. Phase 5 can revisit it.
Would flip if: a demerger's spun-off shares are found to list far from the implied value on average.

## [2026-11-28] Every security that stopped trading gets an ending, valued conservatively
Why: survivorship bias hides in how vanished stocks are valued (Lesson 15). Evidence in order:
1. NSE's delisted list (stops Nov 2020), from 30 days before the last trade to 3 years after;
2. a scheme notice within 60 days of the last trade (merged);
3. a later rename to a symbol that trades again (relisted);
4. still on NSE's listed-equities list with the same ISIN (suspended);
5. otherwise unexplained.
Holder values are in config: voluntary delisting and merger pay the last price; compulsory delisting, liquidation, suspension, relisting after insolvency and unexplained pay **0**.
Alternative considered: the last traded price for all. Rejected: it books money nobody could collect, for exactly the stocks that went worst.
Would flip if: a source of real payouts (exit-offer prices, insolvency recoveries) becomes available.

## [2026-11-28] Index names are stored as printed; config aliases join NSE's renames
Why: NSE renamed its indices ("S&P CNX Nifty" in 2010, then "CNX Nifty", then "Nifty 50"), and the 2026 bundle has about 150 of them. Every row is kept under the name printed that day, and `indices.aliases` lists, per series, the names it went by. `stockup indices show` checks that no day has two names and no bundle day is missing.
Alternative considered: a hard-coded name map in code. Rejected: it isn't reviewable, and new renames would need a code change.
Would flip if: NSE publishes an index code that stays fixed across renames.

## [2026-11-28] Broken archive files: a wrong-day bundle is kept as evidence; an empty member is a day without rows
Why: in the full 2010–2026 download (4,193 bundles), two files were not what their name says. PR020118.zip (2 Jan 2018) holds 2 Jan 2019's files. It stays in the raw store, the day is recorded as `no_file` and the run goes on. PR100122.zip (10 Jan 2022) has a 0-byte bc file. Ingest reads that as no notices that day and reports it in its summary. Each notice is repeated on several days around its ex-date, so an empty day at worst makes one notice "known" a day later.
Alternative considered: stopping the run on either. Rejected: there is nothing to retry; NSE's archive simply has these files.
Would flip if: such files start appearing often (a sign the archive, or the way we read it, changed).

## [2026-11-28] Total-return indices come from files the user downloads from niftyindices.com
Why: SPEC needs Nifty 50/500 TRI as the benchmark, and NSE's PR bundle has only price indices. niftyindices.com's data feed needs a logged-in session (it answered with a redirect to its login page), and we don't automate logins. The user downloads one-year CSVs (price and TRI reports) into `data/inbox/tri/`, and `stockup indices import` saves each one to the raw store as source `niftyindices`, rebuilds `index_history` from all saved files, refuses conflicting values, and lists missing years and trading days.
Alternative considered: building TRI ourselves from index constituents and their dividends. Rejected for now: the historical constituent lists aren't in our data yet.
Would flip if: niftyindices offers a public, no-login download, or Phase 4's constituent history makes a self-built TRI checkable.

## [2026-11-28] A parser fix re-derives every stored notice's actions; the bundles aren't re-read
Why: corporate-action text is stored as printed (`corp_notices.purpose`), and the parsed actions are derived from it. When `corpact.ParserVersion` goes up, `bundles ingest` deletes all `corp_actions` and re-parses all 37,115 notices in one transaction, which takes about a second. Versions 2–4 came out of reading the full 2010–2026 download's unparsed list:
- splits with the rupee sign left out ("FVSPLIT10TO2", "FV SPL 10 TO 2") and other spellings ("STK SPT10 TO1", "FVS", "CNSLDATN");
- "SUB DIV FRM RS 10 TO RS 2", which was being read as a *dividend*;
- special dividends in short forms ("INTDV/SPDV - RS 10 & 15" is ₹25), with a bare DIV label beside the amounts no longer counted as a second dividend of unknown size;
- bonuses in debentures or preference shares, and "CAP RED", counted as schemes.
Unparsed notices went from 604 to 492, and dividends of unknown amount from 194 to 124. Every new rule has a real purpose text in its test.
Alternative considered: re-ingesting the bundles from the raw store. Same result, but it also redoes identity resolution and takes minutes for nothing.
Would flip if: parsing starts to depend on more than the purpose text (then the bundle must be re-read).

## [2026-11-28] After 2010 the price test also fills in splits NSE didn't list, from ₹2 up, never where a notice explains the move
Why: NSE's bc file misses some splits (SHRIRAMFIN ₹10 → ₹2 in Jan 2025, WEL, DOLPHIN, ETF unit splits in 2024), and NSE's pd file has no split flag, so those days showed −80% to −90% "crashes". The pre-2010 price test also runs later (`returns.infer_after_bundle_start`), but within 10 days of a notice that has a share-count action, a scheme or a rights issue it is skipped, and a listed dividend comes off the previous close first. STAR (Strides) paid ₹500 on an ₹882.30 close in Dec 2013 and had been inferred as a ×2.5 split *on top of* the dividend. Validated against every listed split and bonus of 2010–2026: 968 of 1,154 found. Of the first 200 later finds, 171 were 5-paise ticks on stocks under ₹1 (₹0.10 → ₹0.05), so `returns.infer_min_price` is ₹2. That leaves 25 later finds, each a drop that persisted 10 days on.
Alternative considered: keeping inference before 2010 only. Rejected: the missed splits are big, liquid stocks, exactly the ones a backtest would hold.
Would flip if: a complete split list becomes available (then notices alone again after 2010).

## [2026-11-28] A dividend larger than half the price stands only if the next open shows it
Why: a "dividend" above `returns.max_dividend_share` of the previous close is usually a misread (paise, or a percentage of face value), so it's treated as of unknown size. But MAJESCO really paid ₹974 on a ₹985.65 close (Dec 2020, after selling its US business) and opened at ₹11.65. Treating that as unknown recorded a −98.8% day for holders who got their money back. When the ex-date open is the previous close minus the dividend (within `returns.check_tolerance`), the dividend stands. 3 such dividends were kept and 1 rejected.
Alternative considered: raising the threshold. Rejected: the misreads are just as large.
Would flip if: a kept huge dividend turns out to be wrong.

## [2026-11-28] Same issuer, new ISIN after a pause: reissued, valued only when the price confirms a plain share-count change
Why: a consolidation or capital reduction can give the shares a new ISIN and symbol after a pause of two weeks or more (SUBEX → SUBEXLTD in 2020, SEINVEST → SEINV in 2011). The 7-day rename rule doesn't bridge that, so the old line looked like a stock that died worthless. Now a later ISIN with the same issuer code (ISIN characters 1–7), also ordinary shares ("01"), starting within `endings.reissue_window_days` (90) is the same company. The holder keeps the last price (`reissued`) when the new price is confirmed as a plain change, either by a split/consolidation notice in the pause or, for pauses up to 30 days, by the price alone at ×1 or an `infer_factors` ratio either way. Otherwise it's `reissued_unvalued` and ends at 0: insolvency restructurings (RUCHISOYA, MONNETISPA) reopen at ratios that fit nothing. 10 are valued and 9 are left at 0, including SEZALGLASS, NISSAN and DYNASYS, which probably are ×10 consolidations whose price drifted outside ±8%. Endings are now built only for shares (`endings.security_kinds`: equity, plus pre-2011 securities whose kind isn't known yet). Rights entitlements and funds were 254 of the "unexplained".
Alternative considered: joining reissues as renames in the security master. Rejected for now: a capital reduction can change what a share is worth, which a rename doesn't.
Would flip if: a source of the real reduction ratios appears (then reissues can be chained with their factor).

## [2026-11-28] Open: mergers where only the buyer's notice exists stay unexplained, valued at 0
Why: 475 stocks still end "unexplained", about 165 of them last traded at ₹20 or more. Many are known mergers (MINDTREE into LTIMindtree 2022, TATAMETALI into Tata Steel 2024, INOXLEISUR into PVR 2023, GRUH into Bandhan 2019, and IPCL and IBP before 2010). NSE's delisted list doesn't record mergers, and the scheme notice is usually under the *buyer's* symbol, so there's no link to the absorbed company. Valuing them at 0 is conservative but too pessimistic: absorbed companies are usually bought at a premium. It's recorded, not guessed: a merger list (from the user, or from BSE/NSE scheme filings in Phase 3) is the fix.
Would flip if: such a list is imported.

## [2026-12-06] Results come from NSE's monthly filing lists, on NSE's new nseindia.in host
Why: the 2026-12-06 spike found that the results APIs on www.nseindia.com now answer 301 → www.nseindia.in. Its certificate is issued to "National Stock Exchange of India Ltd." (DigiCert), so it's NSE's own new domain, and the XBRL archive links moved to nsearchives.nseindia.in. A date-range query returns every company's filings for a month with no cap: 1,688 rows for Nov 2018, SBI included. So the lists cost about 330 requests in total, not one per company. There are two APIs:
- **results** (periods to Dec 2024): queried per list (Quarterly, Annual, Half-Yearly). The March Quarterly and Annual rows usually point at the same XBRL file, so downloads dedupe by file name.
- **integrated** (2025 on): ignores the period filter and `page`, but honours `size`. A page short of `totalCount` is refused.

A month is fetched again until `filings.relist_days` (15) after it ends, then never.
Alternative considered: one request per company (moatscan's way). Rejected: about 3,000 companies × 2 APIs, and delisted companies would have to be known in advance.
Would flip if: the range query starts capping rows. Then compare one month's total with per-company queries.

## [2026-12-06] A filing's available_at is NSE's broadcast time of the XBRL file, else its filing time (estimated)
Why: the list's broadcast time is when the machine-readable file was disseminated, and in 2018–19 that was often weeks after the PDF results. SBI's Sep-2018 quarter shows 29 Nov 2018, though SBI announced in early November. Using it is late but never early, which is the safe direction (Lesson 12). When the broadcast time is missing, the filing time is used and marked estimated (`available_est`). The results API has `filingDate` and `exchdisstime` (the later one is used). Every SEBI integrated revision has no broadcast time but has a `revised_Date`. A file named by several rows is public from the earliest of them.
Alternative considered: the legal deadline whenever the broadcast time is missing. Rejected: a real filing time is better evidence than a worst case, and a late filer's time can be *after* the deadline.
Would flip if: a source of the original announcement times appears (BSE/NSE announcement feeds). Numbers could then be dated to the PDF results, earlier.

## [2026-12-06] Store only the headline numbers; everything else is re-read from the raw store when needed
Why: a file carries about 600 facts, many of them segment rows, breakdowns and text. At about 130,000 files, storing all of them would be about 80 M rows. `xbrl_facts` keeps the dimensionless numeric facts, as filed (rupees, shares, ₹/share), with element names stored once in `xbrl_elements`. Facts are linked to the parse, which is replaced when `ParserVersion` changes. A number the company didn't report has no row (not reported ≠ 0).
Alternative considered: all facts (moatscan's choice at 391 files). Rejected at this scale.
Would flip if: Phase 5/6 need segments or breakdown rows for many companies. Then bump `ParserVersion` and widen the filter; `filings ingest` re-reads the raw files.

## [2026-12-06] The XBRL reader is written for stockUp, from moatscan's recorded findings, not its code
Why: CLAUDE.md says moatscan's code is not copied. (A copy was made by mistake this session and removed before anything was committed.) The reader repairs the two defects moatscan's survey recorded: stated periods beat declared ones, and missing main contexts are rebuilt from stated dates or from `<X>D`'s end. Unlike moatscan, one bad fact is skipped and counted (`xbrl_parses.skipped`) instead of failing the file: in a 130,000-file backfill, one malformed number shouldn't hide the other 599. Checked on moatscan's 391 real files: 0 failures, and 270 files repaired, the same count moatscan reported. The fact count is 244,941 vs moatscan's 244,851.
Would flip if: skipped facts turn out to hide systematic problems. Then the affected files fail and are listed.

## [2026-12-06] The preferred view downloads first; the backfill runs for days inside the daily task's lock
Why: the lists point at roughly 100–130 k files. At NSE's 3 s politeness gap that's 4–5 days. The order is: the preferred view of each company and period (consolidated if the company filed one for that period, else standalone), newest period first, then the rest. So a usable dataset exists early (mutation-checked: flipping the priority fails the test). `fetch filings` takes the same run lock as prices. The daily task now runs `fetch filings -for 7h` after prices and bundles, which keeps it inside the task's 8 h limit, so the backfill continues every night and then stays current.
Would flip if: NSE starts blocking at this request volume. Then lengthen the gap for documents only.

## [2026-12-06] Filings match a security by ISIN, then symbol, on the period end, then the publish day
Why: nothing joins without a date. ISIN names one share class. The integrated API has no ISIN, so the symbol is the fallback. The period end comes first, the publish day second, so a company renamed between the two still matches. Unmatched rows are tried again on every `filings ingest`, because a company's first results can precede its first trading day. `rebuild prices` now re-ingests filings too, since it renumbers securities.
Would flip if: a share class with no ISIN in the list (integrated) is matched to the wrong line by symbol. Then use the XBRL file's own ISIN or BSE code as a second key.

## [2026-12-06] Real exchange files stay out of the repo; tests on them are opt-in
Why: the repo is public, and SPEC §2.4 says raw exchange data is never published. The XBRL and list tests use made-up documents shaped like the real ones. The real-file runs read a folder named in `STOCKUP_XBRL_DIR` or `STOCKUP_LIST_DIR`.

## [2026-12-07] Facts are stored as filed, even when the company's own sums don't add up; Phase 4 picks the usable line
Why: Amara Raja's (ARE&M) FY2025 consolidated filing reports profit for the period ₹944.67 crore, but "attributable to owners" ₹0 and "to non-controlling interests" ₹0. The two should add up to the total, so the zeros are a filing error. moatscan had copied the 0 into its table, and stockUp stores it too. That is correct for a store of what was filed, wrong for a score. Phase 4's as-of reader will use profit for the period whenever owners + non-controlling ≠ total, and record the fallback.
Would flip if: a company is found where the total itself is the wrong line.

## [2026-12-07] Phase 3 gate check: 7 companies, every year both sources have
Run on the first 459 real files (TCS, ITC, Reliance, L&T, Amara Raja, Suzlon, Infosys):
- **Against moatscan's reconciled annual table** (an independently written parser of the same NSE files; moatscan itself was checked against Screener and annual reports): all 88 company-view-years agree on full-year revenue and profit to the rupee crore. Equity matches in all 45 years where both have it. Pre-FY2023 March filings carry no balance sheet in either source.
- **Against published results:** TCS FY2024 consolidated revenue ₹2,40,893 cr and profit to owners ₹45,908 cr; Infosys FY2024 ₹1,53,670 cr and ₹26,233 cr.
- 0 of 459 files failed to parse, and 301 needed a context repair. 2 files listed by NSE are missing from its archive (404).
What it doesn't prove: the same NSE files feed both sides of the moatscan comparison. Only the published-results checks are independent of NSE's XBRL.

## [2026-12-07] An integrated page is refused only when it has fewer rows than totalCount; a bad list no longer blocks documents
Why: the first backfill run stopped after 22 s. NSE answered integrated_2026-11 with 3,222 rows and a totalCount of 7, minutes after a fetch where both were 3,222. The guard is against a cut-off page, so only rows < totalCount is refused. Rows > totalCount keep every row and print a note. Also, `fetch filings` now reports a list error and still downloads documents, and the error still sets the exit code. One unreadable list must not stall a multi-day backfill.
Would flip if: a page with more rows than totalCount turns out to hold rows from outside the requested month (then filter rows by date).
