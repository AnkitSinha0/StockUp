# Lesson 05: Growth, CAGR, and why the past isn't a promise

**Not investment advice.** The real numbers here come from Screener exports downloaded for moatscan in October 2026. stockUp itself doesn't use Screener.

## 1. The idea

**Growth** means the company sells more (sales growth) and earns more (profit growth) each year. It's one of the three sources of return (Lesson 01): if profit doubles and the P/E stays the same, the share price doubles.

There are three ways to measure it, and each tells a different story:

| Measure | Plain meaning | Weakness |
|---|---|---|
| **CAGR** (compound annual growth rate) | "If it had grown at the same rate every year, what rate would get from the first number to the last?" | Uses only **two** numbers, the first year and the last. A bad starting year makes it look great |
| **Median yearly growth** | List each year's growth, sort them, take the middle one: "what does a *typical* year look like?" | Ignores how big the good years were |
| **Consistency** | "In how many years did it grow at least 10%?" | Says nothing about *how much* |

```
CAGR = (last ÷ first)^(1 ÷ years) − 1
```

## 2. Worked example (real numbers, sales in ₹ crore)

**L&T: how a bad starting year inflates CAGR.** In FY2021, the COVID year, L&T's sales *fell* 6.5%:

| Start year | End year | 5-year CAGR |
|---|---|---|
| FY2020 (a normal year, ₹1,45,452 cr) | FY2025 | **11.9%** a year |
| FY2021 (the COVID dip, ₹1,35,979 cr) | FY2026 | **16.0%** a year |

The business didn't get 4 points better; the starting point just got lower. Anyone quoting "5-year growth" in 2026 starts from FY2021 and gets the flattering number.

**TCS: average vs typical.** Its yearly sales growth from FY2018 to FY2026:

```
4.4%  19.0%  7.2%  4.6%  16.8%  17.6%  6.8%  6.0%  4.6%
```

- 5-year CAGR (FY2021 → FY2026): **10.2%**
- Median (the middle value once sorted): **6.8%**
- Years with growth of 10% or more: **3 of 9**

Two strong years, FY2022–FY2023 in the post-COVID tech boom, lift the CAGR. In a *typical* year TCS grew about 7%, and in the last three years it grew 6–7%, 6% and 5%. If you buy expecting 10%, you're probably paying for the boom years.

## 3. How stockUp uses this

Research gives a blunt answer about past growth: **long-term earnings growth shows no persistence beyond chance.** Companies that grew fast over the last five years are barely more likely than others to grow fast over the next five (Chan, Karceski & Lakonishok 2003). NSE's own Quality index scores how *stable* earnings growth is, not how high.

So stockUp:
- **Never rewards a high growth rate by itself.** Fast past growth is not a buy signal.
- **Uses growth consistency as a stability check** inside the quality score, measured with the median and consistency (Phase 6).
- **Treats growth from a loss as not meaningful.** Going from a ₹3 cr loss to a ₹9 cr profit isn't "−400%" or "+400%". It's stored as not meaningful and counted as a missed year.
- **Shows CAGR for display only.**

## 4. The beginner mistake

**Extrapolating:** "It grew 20% a year for 5 years, so it'll keep doing that." Growth slows as companies get bigger, because doubling ₹2.5 lakh crore of sales is harder than doubling ₹2,500 crore. Competitors also notice profitable markets. Past growth tells you what the business *has been able* to do, not what it will do.

The P/E already assumes some future growth (Lesson 07). If you pay for 20% growth and get 7%, the price falls even though the business is fine.

## 5. Self-check

1. A company's sales went 100 → 80 (a crisis) → 120 over 2 years. What's its 1-year growth from the crisis year, and why is it misleading?
<details><summary>Answer</summary>120 ÷ 80 − 1 = <b>50%</b>. It's misleading because most of it is recovery back to where the company was. Over the 2 years, 100 → 120 is only about 9.5% a year.</details>

2. Why use the median rather than the average of yearly growth?
<details><summary>Answer</summary>One extreme year, such as a post-COVID rebound or a one-off order, dominates the average. The median shows a typical year, which is what you're buying into for the long term.</details>

3. Company A grew profit 25% a year for 5 years. Company B grew 9% a year with no bad year. Why doesn't stockUp rank A higher for that?
<details><summary>Answer</summary>High past growth doesn't reliably continue, so it isn't evidence of future returns, and the price often already reflects it. B's steadiness is a quality signal, a sign of a stable business. A's 25% is a number to understand, not to pay for.</details>
