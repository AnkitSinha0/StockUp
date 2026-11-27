# Lesson 07: Valuation: P/E, EV/EBIT, margin of safety, and not overpaying

**Not investment advice.** The real P/E numbers come from Screener exports downloaded for moatscan on 4 Oct 2026. Numbers marked *illustrative* are made up.

## 1. The idea

Lesson 01 showed that the **price you pay** decides whether a great company becomes a great investment. Valuation is how you judge that price.

- **P/E (price ÷ earnings per share):** how many rupees you pay for ₹1 of the company's yearly profit. A P/E of 20 means you pay ₹20 for every ₹1 it earns in a year.
- **Earnings yield (EPS ÷ price):** the same thing turned upside down. A P/E of 20 is an earnings yield of 5%: for every ₹100 you invest, the company earns ₹5 a year on your behalf. It's useful for comparing with a fixed deposit, but unlike a deposit that ₹5 can grow, or shrink, every year.
- **EV/EBIT:** a fairer price tag than P/E.
  - **Enterprise value (EV)** = market value of all shares + debt − cash. It's what you'd pay to buy the *whole business*, including its loans, minus the cash you'd find inside.
  - Dividing by **EBIT** (operating profit before interest and tax) compares companies with different amounts of debt fairly. A company can look cheap on P/E just because it borrowed a lot.
  - In a 40-year test of US value measures, EV/EBIT-style ratios picked winners best (Gray & Vogel 2012).

**"Expensive" is relative.** A P/E of 30 isn't automatically too high, and 15 isn't automatically cheap. Ask: compared with **similar companies** (same sector)? With **its own past**? With **its growth and quality**?

**Margin of safety:** buy only at a price comfortably *below* what you think the business is worth. Your estimate might be wrong, and the gap is your cushion.

## 2. Worked example

**EV/EBIT** (*illustrative*, using Lesson 03's company). Its shares are worth ₹2,000 cr in the market. It has ₹100 cr of debt and ₹130 cr of cash. So EV = 2,000 + 100 − 130 = **₹1,970 cr**, and EV/EBIT = 1,970 ÷ 160 = **12.3**: the operating profit "pays back" the whole business in about 12 years.

**P/E compared with each company's own history** (real, 4 Oct 2026):

| Company | P/E now | Its usual P/E (10-year median) | Now ÷ usual | Reading |
|---|---|---|---|---|
| TCS | 15.3 | 25.4 | **0.60** | Much cheaper than usual. Is the market right that growth has slowed (about 6% a year lately, Lesson 05)? |
| ITC | 15.5 | 21.2 | **0.73** | Cheaper than usual |
| Amara Raja | 14.1 | 18.5 | **0.76** | Cheaper than usual, but ROCE is falling (Lesson 06) |
| Reliance | 19.6 | 22.1 | **0.89** | Around usual |
| L&T | 31.6 | 26.8 | **1.18** | Above usual, but not extreme |
| Suzlon | 16.7 | 27.0 (6 years) | **0.62** | Looks cheap. **Read the warning below** |

**Why Suzlon's P/E misleads.** In FY2025 and FY2026, Suzlon's *net profit was bigger than its profit before tax*. In FY2026 it was ₹3,163 cr net vs ₹2,422 cr before tax. That happens when a company books a **tax credit**: past losses reduce future tax, and accounting rules let that benefit be counted as income. It's real, but it doesn't repeat forever. Profit is flattered, so the P/E looks lower than the ongoing business justifies. **A low P/E is only cheap if the "E" is real and repeatable.** Using EBIT, which is before tax, avoids this particular trap.

**Cheap for a reason.** A low valuation can mean the market is too pessimistic, which is an opportunity. It can also mean the business has genuinely got worse, which is called a **value trap**. TCS at 0.60× its usual P/E could be either. The annual report and the growth trend decide which, not the P/E.

## 3. How stockUp uses this

- The **value** part of the score combines EV/EBIT, earnings yield and cash-flow yield (Phase 6). Combining several measures makes one distorted number matter less.
- Value is compared **within the sector**, then blended with quality and momentum into one score. That's how a cheap but broken company (a value trap) gets pulled down by its poor quality, and a great company at a silly price gets pulled down by its valuation.
- Prices come from the exchange's daily price file. Earnings come from filings, used only after their publish time (Lesson 12).

## 4. The beginner mistake

**"It fell 30%, so it's cheap."** A price fall means nothing on its own. What matters is the price compared with earnings, and whether those earnings will last. A company whose profit fell 50% is *more* expensive after a 30% price fall.

**And the opposite: "Great company, any price is fine."** Recall Lesson 01's table: the same business returned 5.7% or 17.1% a year, depending only on the P/E you paid and the P/E you sold at.

## 5. Self-check

1. A company is worth ₹5,000 cr in the market, has ₹2,000 cr of debt and ₹500 cr of cash, and EBIT of ₹650 cr. What's its EV/EBIT?
<details><summary>Answer</summary>EV = 5,000 + 2,000 − 500 = 6,500. EV/EBIT = 6,500 ÷ 650 = <b>10</b>. Notice its P/E could look low just because the debt sits outside the share price; EV/EBIT counts the debt.</details>

2. Net profit is higher than profit before tax. What's going on, and how does it affect P/E?
<details><summary>Answer</summary>A tax credit, often from past losses, has been booked as income. Profit is temporarily flattered, so EPS is higher and the P/E looks lower than the ongoing business justifies. Check the tax line before trusting a "cheap" P/E.</details>

3. An earnings yield of 6.5% vs a fixed deposit at 7%. Is the deposit better?
<details><summary>Answer</summary>Not necessarily. The deposit's 7% is fixed. The company's 6.5% can grow every year, but it can also shrink, and the share price can fall. You're being paid for taking on that uncertainty. It's a comparison, not an answer, which is why stockUp never decides on one number.</details>
