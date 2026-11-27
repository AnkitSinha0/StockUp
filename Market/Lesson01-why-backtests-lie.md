# Lesson 01 — Why backtests lie: survivorship and look-ahead

Arrives with Phase 0 and is needed before the time model and identity code. Basics already taught in moatscan are linked, not repeated: [how investors make money](../../moatscan/JIT/Market/Lesson01-how-investors-make-money.md), [losses hurt more](../../moatscan/JIT/Market/Lesson02-losses-hurt-more.md), [where filings come from](../../moatscan/JIT/Market/Lesson09-filings.md). **Not investment advice.**

## 1. The idea in plain words

A **backtest** asks: "If I had followed these rules in the past, what would have happened?" It is only honest if, at every past date, the rules see **exactly what an investor could have seen that day**. No more and no less.

Two leaks break this, and both make results look better than reality:

- **Survivorship bias.** You test on companies that exist *today*. The ones that went bust, were delisted or merged away are missing. They were often the worst losers. Your past "universe" has been cleaned of its disasters.
- **Look-ahead bias.** You use a number before it was public. A company's quarterly results describe the quarter ending 30 September, but Indian companies have up to **45 days** to publish quarterly results and **60 days** for annual ones (SEBI LODR Regulation 33). A rule that "knows" Q2 profit on 1 October is reading the future.

A third, quieter leak is **restatement**. Companies correct old numbers later. Databases often show only the corrected version, which investors at the time never saw.

## 2. Worked ₹ example (illustrative numbers)

**Survivorship.** In 2016 you put ₹1 lakh into each of 10 stocks, ₹10 lakh in total. By 2026, 8 of them are up 80% on average, and 2 collapsed and were delisted, each worth about ₹5,000 at the end.

| | Invested | Worth in 2026 | Return |
|---|---|---|---|
| Real investor (all 10) | ₹10,00,000 | 8 × 1.8 L + 2 × 0.05 L = ₹14,50,000 | **+45%** |
| Backtest on today's list (8 survivors) | ₹8,00,000 | 8 × 1.8 L = ₹14,40,000 | **+80%** |

Nothing about the strategy changed. The backtest just forgot the two disasters. A 2026 study of NIFTY Smallcap 250 suggests discounting survivor-only backtest returns by **20–25%** (arXiv 2603.19380, cited in the research report).

**Look-ahead.** Company X's September-quarter profit fell 40%. The result was broadcast on **14 November**, and the stock fell 15% on 15 November. A backtest that rebalances on 1 October with that quarter's number "sees" the collapse coming, sells X, and avoids the 15% fall. In reality nobody knew until 14 November. The backtest has invented skill.

## 3. How stockUp uses this

- Every fact has a `period` (what it describes) and an `available_at` (when the public could know it). A backtest at date T may read only facts with `available_at ≤ T`. A test will prove it.
- A stock is an internal `security_id`. Symbols and ISINs are dated labels attached to it, so a renamed or delisted company is still the same row, and a reused ticker is a *different* row.
- The universe is rebuilt **for each past date** from that day's exchange price file (bhavcopy), which still includes companies that later died. Delisted stocks get their real final value, even when that value is close to zero.
- A corrected filing is stored as a **new version** with its own `available_at`. The old version stays, so a backtest sees what people actually saw at the time.

## 4. The beginner mistake

"I'll download today's Nifty 500 list and the last 10 years of results for each company, then test my rules."

That one sentence commits all three leaks at once:
- **Survivorship:** today's list.
- **Look-ahead:** results with no publish dates.
- **Restatement:** a database's latest corrected numbers.

The backtest will look brilliant, and the real money will not match it.

## 5. Self-check

1. A backtest rebalances on 1 August 2024 and uses a company's June-quarter results. What fact do you need before you can say that's allowed?
   <details><summary>Answer</summary>The date and time the results were actually published, their <code>available_at</code>. If the company published on 10 August, the 1 August rebalance must not see them and has to use the March-quarter numbers instead. The quarter-end date alone isn't enough.</details>

2. Why does survivorship bias almost always make returns look *better*, not worse?
   <details><summary>Answer</summary>Companies mostly disappear because something went wrong: bankruptcy, fraud, forced delisting. Some leave on good terms (a takeover at a premium), but the left tail dominates. Removing them removes the worst outcomes.</details>

3. A delisted company's ticker `ABC` is reused in 2025 by a brand-new company. Your backtest looks up "ABC" for 2019. What goes wrong if the key is the symbol, and how does stockUp avoid it?
   <details><summary>Answer</summary>The 2019 lookup could return the new company's data (or merge both histories) and give a fake price path. stockUp keys on an internal <code>security_id</code>. "ABC" maps to one security for its old dates and a different one from 2025, so every symbol lookup needs a date.</details>
