# Lesson 13: Prices, splits, bonuses, dividends, and total return

**Not investment advice.** The file details come from real NSE daily price files (bhavcopies) downloaded on 27 Nov 2026. Numbers marked *illustrative* are made up.

## 1. The idea

**One day, one row.** Every trading day, NSE publishes a **bhavcopy**: one row per security that traded that day. The columns that matter:

| Column | Plain meaning |
|---|---|
| **Open / High / Low / Close** | The first trade price, the highest, the lowest, and the official closing price (a weighted average of the last 30 minutes) |
| **Last** | The very last trade price. Usually close to Close, but not always the same |
| **Previous close** | Yesterday's official close, exactly as it was. It is **not** adjusted for a split or bonus: on TCS's 1:1 bonus day (31 May 2018) the file shows a previous close of ₹3,514.10 and a close of ₹1,741.05. The fake halving is in the raw data, and fixing it is stockUp's job |
| **Volume / Turnover** | How many shares traded, and their total value in ₹. Turnover is how stockUp measures liquidity: can you buy without moving the price? |
| **Series** | The trading category. **EQ** = normal shares. **BE** = "trade-to-trade": every trade must be settled by actual delivery, used for stocks under surveillance, which is itself a warning sign. **BZ** = companies that broke listing rules |

**Corporate actions change the price without changing your wealth.** A company can change its shares in ways that make the price jump with nothing really happening:

- **Stock split.** One share becomes several, e.g. ₹10 face value → two ₹5 shares. The price halves, but you now hold twice the shares.
- **Bonus issue.** Free extra shares from the company's reserves, e.g. 1:1 means one free share per share held. The price roughly halves; your holding value doesn't change.
- **Dividend.** The company pays cash. On the **ex-dividend date** the price drops by roughly the dividend, because the cash has left the company and landed in your bank account.

So a raw price chart can show a 50% "crash" that cost nobody anything. To measure what an investor really earned, prices must be **adjusted**: every price before the event is scaled to match the share count after it.

**Total return** = price change + dividends received (reinvested). A **total return index (TRI)** does this for a whole index. Over 20 years, the gap between the Nifty price index and the Nifty TRI is large, because dividends compound too (Lesson 01). That's why stockUp is always compared against **Nifty 500 TRI**, never the plain price index.

## 2. Worked example (*illustrative numbers*)

You own 100 shares at ₹1,000, worth ₹1,00,000. The company does a **1:1 bonus**, and the next day the stock trades at ₹505.

| | Raw prices | Adjusted for the bonus |
|---|---|---|
| Day before | ₹1,000 | ₹1,000 × ½ = **₹500** |
| Day after | ₹505 | ₹505 |
| "Return" | **−49.5%** (fake crash) | **+1.0%** (what really happened) |
| Your holding | — | 200 shares × ₹505 = ₹1,01,000 ✔ |

A backtest using raw prices would think a momentum stock collapsed, sell it, and invent a loss.

**Dividends.** A stock goes from ₹200 to ₹210 in a year and pays a ₹6 dividend:
- Price return: 210 ÷ 200 − 1 = **5%**
- Total return: (210 + 6) ÷ 200 − 1 = **8%**

Three points a year missed by ignoring dividends compounds to a big difference over decades.

## 3. How stockUp uses this

- **Phase 1** downloads every bhavcopy since 2005 and stores the prices **exactly as NSE published them**: raw and unadjusted, with the file's publish time as `available_at`. NSE changed the file format on 8 July 2024. On 5 July 2024 both formats exist, and they match row for row, which gives the two parsers a real cross-check.
- **What gets kept.** It keeps series EQ, BE and BZ. It also records what each security is from its ISIN, because the EQ series also contains ETFs and mutual-fund units (ISINs starting `INF`). Only company shares (`INE`) will enter the stock universe.
- **Phase 2** builds **adjustments** separately from the raw prices, which are never overwritten. A mistake can be fixed and everything recomputed.
  - **From 2010:** the actions come from NSE's daily corporate-action list, e.g. `BONUS 1:1/DIV-RS 29`. Every split or bonus is **checked against the price**: on a 1:1 bonus the stock must open near half its previous close, or NSE's own ex-bonus flag (`XB`) must mark that day. One that fails the check isn't applied, and it is flagged for review. That's how a withdrawn or rescheduled action is caught.
  - **2005–2009:** NSE's archive has no corporate-action list. A split or bonus is **inferred** when a stock opens far below its previous close at a standard ratio (½, ⅕, 1/10…). Daily price limits make that impossible on a normal day. Dividends can't be seen this way, so for those years returns leave dividends out, and a backtest over them understates returns slightly.
  - **NSE's list isn't complete.** Some later splits are missing from it: Shriram Finance's ₹10 → ₹2 split of January 2025, for one. The same price test fills those in, but only on days no listed split, bonus, merger or rights issue explains. A listed dividend comes off the previous close first, so a big special dividend isn't mistaken for a split. Checked against all 1,154 listed splits and bonuses of 2010–2026, the test finds 968 of them.
  - **Below ₹2, prices are too coarse to read.** Prices move in steps of 5 paise (the *tick size*), so a 10-paise stock printing 5 paise "halves" without anything happening. Nothing is inferred under ₹2. Those moves stay flagged, and the stock universe excludes such stocks anyway.
  - **A dividend can be most of the price.** Majesco paid ₹974 on a ₹985.65 share in December 2020, after selling its US business, and opened at ₹11.65. A dividend that large is normally a misread figure, so stockUp keeps it only when the next open shows the money really left the share price.
  - **Demergers:** when a company spins off a division, its price falls because holders receive shares of the new company. stockUp treats that day as value-neutral, the usual approximation, and flags it.
  - **Daily total return** = (close × share factor + dividend) ÷ previous close − 1.
- **Returns and liquidity.** Every return the engine uses (momentum, volatility, backtests) comes from adjusted prices plus dividends. Liquidity comes from turnover in ₹, not share count, because a ₹10 stock and a ₹10,000 stock trade very different share counts for the same money.

## 4. The beginner mistake

**Trusting a raw price chart.** "It fell 50% overnight!" is often a split or a bonus. Before reacting to any big one-day move, check the company's announcements for a corporate action.

**Ignoring dividends.** Comparing your portfolio with the price index rather than the TRI makes the index look worse than it is. Your engine then looks better than it is.

**Mistaking BE for a normal series.** A stock moved from EQ to BE is under exchange surveillance. That's information, not noise.

## 5. Self-check

1. A stock at ₹800 does a 1:4 split: each share becomes 4. It opens next day at ₹204. What really happened?
<details><summary>Answer</summary>The adjusted previous price is 800 ÷ 4 = ₹200, so the stock rose 2%. A raw-price backtest would see a 74.5% fall.</details>

2. Why does stockUp keep raw prices and store the adjustments separately, instead of saving adjusted prices directly?
<details><summary>Answer</summary>Adjustments depend on corporate-action records, which can be wrong, late or corrected. If only adjusted prices were saved, a mistake would be baked in for good. With raw prices kept, the adjustment can be recomputed whenever the records are fixed, and the raw data stays the untouched evidence.</details>

3. Your engine returned 12% a year over 10 years. Nifty 500 returned 11% (price index) and 12.4% (TRI). Did it beat the market?
<details><summary>Answer</summary>No. The fair comparison is the TRI, because your engine's 12% includes dividends. Against 12.4% it lost by 0.4 points a year. Against the price index it would wrongly look like a winner.</details>
