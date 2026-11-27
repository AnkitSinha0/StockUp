# Lesson 10: Quarters, years-to-date, trailing 12 months, and corrected numbers

**Not investment advice.** The TCS and L&T examples are real NSE filings fetched for moatscan in October 2026. Numbers marked *illustrative* are made up.

## 1. The idea

A company's results come in **periods**, and mixing them up is one of the most common data mistakes.

| Period | Plain meaning | Example (Indian financial year ends 31 March) |
|---|---|---|
| **Quarter** | 3 months | Jul–Sep 2025 = "Q2 FY2026" |
| **Year-to-date (YTD)** | From the start of the financial year up to this quarter | Apr–Sep 2025 = "H1 FY2026" (first half) |
| **Full year** | 12 months, April to March | Apr 2025–Mar 2026 = "FY2026" |
| **Trailing twelve months (TTM)** | The **latest** 4 quarters added up, whatever the financial year | Oct 2025–Sep 2026, known after the September 2026 results |
| **Point in time** | A date, not a period | "on 30 Sep 2025" (a balance sheet) |

**Flows vs levels.** Profit and sales are **flows**: they add up over a period. Debt, cash and equity are **levels**, a snapshot on one day. You can add four quarters' sales to get a year. You can't add four quarters' debt.

**Why TTM matters.** In October 2026, the last full year (FY2026) ended 6 months ago. TTM uses the latest four quarters, so it's the most current view of how big the business is today. "TTM P/E" on websites uses it.

**Corrected numbers.** Companies sometimes re-file a period's results, because an error was found, the accounting changed or there was a merger. The correction gets its **own date**. A careful database keeps the original and the correction, and knows which one was public on any given day.

## 2. Worked example (real filings)

One filing reports several periods side by side. In TCS's September 2024 filing:

| Column | Period | Sales |
|---|---|---|
| Quarter | Jul–Sep 2024 | ₹64,259 cr |
| Year to date | Apr–Sep 2024 (first half) | ₹1,26,872 cr |

**Labels can lie; the numbers don't.** In 74 of 391 NSE XBRL files that moatscan checked, the period *labels* inside the file contradicted the file's own stated dates. In every case the numbers followed the dates: ₹1,26,872 cr is about twice the quarter, so it's six months, whatever the label says. When a label and the numbers disagree, believe the numbers.

**Balance sheets come only twice a year.** Balance-sheet numbers (assets, equity, debt) appear only in the March and September filings, as SEBI requires (Lesson 09). The June and December filings have none.

**A real correction.** L&T re-filed its FY2025 year-end results on 3 July 2025, three months after the original, marked "Revision". From then on there are two versions of L&T's FY2025, each with its own date.

**TTM arithmetic** (*illustrative*): quarterly sales of 70, 72, 74 and 76 add up to TTM sales of **292**. If the last full year was 270, the business has grown about 8% since then.

## 3. How stockUp uses this

**Phase 3** stores each number with:
- its exact **period** (start and end dates);
- whether it's a flow or a level;
- the **view** (consolidated or standalone);
- **when it became public** (`available_at`): the broadcast time, or the revision's own time for a correction.

Each number's period comes from the dates the filing states, and the labels are checked against them. Full years come from the March filings' 12-month figures. TTM is computed from the latest four quarters *that were public on the date in question*.

## 4. The beginner mistake

**Comparing a quarter with the previous quarter.** Many businesses are **seasonal**: festive-season sales, monsoon effects. Compare a quarter with **the same quarter a year earlier** ("year-on-year"), not with the quarter just before.

**And annualising one quarter (× 4)** for a seasonal business: a strong October–December quarter × 4 overstates the year.

## 5. Self-check

1. Q1 sales are 100 and Q2 sales are 110. What should the year-to-date figure in the Q2 filing be?
<details><summary>Answer</summary>210, the first half (April–September). If a file's "year to date" column says 110, it covers only the quarter. That's exactly the label trap above, so check against the numbers.</details>

2. Why can you add four quarters' profit but not four quarters' debt?
<details><summary>Answer</summary>Profit is a flow: it accumulates over time. Debt is a level on a date: four snapshots of the same debt aren't four times the debt. For a year-end debt figure, use the year-end snapshot.</details>

3. A company's FY2025 numbers were corrected in July 2025. A backtest is "deciding" on 1 June 2025. Which version may it use?
<details><summary>Answer</summary>Only the original. The correction wasn't public until July, so using it would be look-ahead bias (Lesson 12).</details>
