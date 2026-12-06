# Lesson 09: Where the numbers come from: company filings

**Not investment advice.** The TCS numbers are from real NSE filings fetched for moatscan on 4 Oct 2026.

## 1. The idea

Every number stockUp uses about a company starts as a **filing**: an official document that a listed company must submit to the stock exchanges (NSE and BSE) by law. The rules come from SEBI, India's market regulator.

| Filing | When | What's in it |
|---|---|---|
| **Quarterly results** | Every 3 months. Due within **45 days** of the quarter's end, and within **60 days** for the year's last quarter (SEBI LODR Regulation 33) | Profit & loss for the quarter and for the year so far |
| **Balance sheet + cash flow** | **Half-yearly**, with the September and March results | What the company owns and owes; cash in and out |
| **Annual report** | Once a year, before the shareholders' meeting | Everything, plus management's discussion, risks, related-party deals and the auditor's report. Read it before buying |
| **Shareholding pattern** | Quarterly | Who owns the company, and how much of the promoters' stake is pledged (Phase 5) |
| **Announcements** | Within hours. Events arising inside the company are due within **12 hours** (SEBI LODR Regulation 30) | Auditor changes, rating changes, fund-raising, regulator orders (Phase 5) |

Since 2018, results are also filed in **XBRL**: the same numbers in a format computers can read, so software doesn't have to read PDFs.

**Three words you'll see on every filing:**
- **Consolidated vs standalone.** *Standalone* is the listed company alone. *Consolidated* adds up the parent and all its subsidiaries (the companies it controls) as if they were one business. For investors, consolidated is usually the true picture.
- **Audited vs reviewed.** Annual numbers are fully **audited**, i.e. checked by independent accountants. Most quarterly numbers get only a lighter **limited review**.
- **Broadcast time.** The moment the exchange made the filing public. Before it, nobody outside the company could know the numbers.

**Owners' share vs total.** A consolidated company may own, say, 70% of a subsidiary. The other 30% belongs to outside shareholders, called the **minority** or **non-controlling interest**. Filings report profit and equity both as a **total** and as **attributable to owners of the parent**. As a shareholder of the parent, your share is the second one.

## 2. Worked example (real filings, TCS)

| Results for year ended | Broadcast on NSE | Days after year end |
|---|---|---|
| 31 Mar 2024 | 12 Apr 2024, 21:01 | 12 |
| 31 Mar 2026 | 09 Apr 2026, 23:42 | 9 |

TCS is fast; the legal maximum is 60 days. Results often come out **in the evening, after trading closes**, so everyone gets the news at the same time, before the next day's trading. A result broadcast at 23:42 on 9 April can first be acted on at the open on 10 April.

TCS's FY2024 profit, from the official file:
- Total profit: ₹46,099 cr
- **Attributable to TCS's own shareholders: ₹45,908 cr.** The ₹191 cr gap belongs to minority shareholders of TCS's subsidiaries.

**Corrections exist.** NSE lists TCS's results for the June 2015 quarter twice: filed in July 2015, and again in October 2016. A later re-filing usually restates old numbers, for example when India moved to new accounting standards (Ind AS) around then.

## 3. How stockUp uses this

- **Phase 3** fetches NSE's monthly lists of results filings, then every XBRL file they point at, and stores each company's headline numbers. Each filing's `available_at` is NSE's **broadcast time** from the list.
- **That time is the machine-readable file's, and it can be late.** In 2018–19 many companies uploaded the XBRL file days or weeks after announcing results as a PDF. SBI's Sep-2018 quarter, for example, shows 29 Nov 2018, though SBI announced in early November. stockUp uses the later time. It costs a little freshness but can never show a number before it was public.
- **Every version is kept.** A correction is a new filing with its own time, and the old one is never overwritten. SEBI's integrated filings mark these as "Revision". A backtest therefore sees what people actually saw on each date (Lesson 12).
- **Unknown publish time.** If NSE gives no broadcast time, stockUp uses the filing time and marks it estimated. If there's no time at all, Phase 4 falls back to the legal deadline (45 or 60 days), so the number can never be used too early.
- **Default view.** Consolidated figures attributable to owners are the default.
- **Phase 5** reads shareholding, pledges and announcements the same way, as dated events.

## 4. The beginner mistake

**Reacting to results-day headlines.** "Profit up 40%!" might compare a strong quarter with a weak one a year ago, or include a one-off gain (Lesson 11). Look at the full year, check whether it's consolidated or standalone, and read the notes.

**And assuming "the numbers" never change.** Companies restate. A number you saw in 2024 may be different in today's data. That's why stockUp keeps dated versions.

## 5. Self-check

1. A company's year ends 31 March. By when must it publish its full-year results?
<details><summary>Answer</summary>Within 60 days, so by about 30 May. Results for the other quarters are due within 45 days of each quarter's end.</details>

2. Consolidated profit is ₹1,000 cr, and profit attributable to owners of the parent is ₹850 cr. Which matters for your EPS, and where did the other ₹150 cr go?
<details><summary>Answer</summary>₹850 cr. The ₹150 cr belongs to minority shareholders of subsidiaries the company doesn't fully own.</details>

3. A result is broadcast at 16:10 on Tuesday, after the market closes at 15:30. When is the first moment stockUp's backtest may act on it?
<details><summary>Answer</summary>Wednesday's open (09:15), the first time anyone could trade after the news was public. Acting on Tuesday's closing price would be using the news before it existed.</details>
