# Lesson 08: Factors: what research says, and how a score is built

**Not investment advice.** Real market numbers say where they came from; details and links are in the research report (`../../reports/Long term AI stock picker.md`).

## 1. The idea

Researchers have studied decades of stock-market data, looking for traits that, *on average and over long periods*, went with better returns. The traits that held up across many countries and decades are called **factors**:

| Factor | Plain meaning |
|---|---|
| **Value** | Cheap compared with its earnings or cash flow (Lesson 07) |
| **Quality** | Profitable, steady, cash-backed, not over-borrowed (Lesson 04) |
| **Momentum** | Stocks that rose most over the past year (skipping the latest month) tended to keep rising for a while |
| **Low volatility** | Steadier stocks did about as well as jumpy ones, with less pain |
| **Size** (small companies) | Long believed to beat large ones. In India it shows **about zero** premium |

**What India's data says:**
- **The academic numbers.** IIM Ahmedabad publishes Indian factor returns built from data that includes companies that later disappeared. Over 1994–2014, momentum earned about **21.9% a year** and value about **15.3%**. These come from portfolios that *buy* the best stocks and *bet against* the worst at the same time. An investor who only buys gets part of that, not all of it.
- **The investable versions.** NSE runs factor indices you can buy as cheap index funds. From April 2005 to February 2026, **Nifty200 Momentum 30** returned 19.2% a year against 15.1% for the Nifty 200, and beat it in 15 of 20 calendar years.
- **The painful part.**
  - Every single-factor index has had worst falls of **55–73%**, close to the market's own. Factors change *relative* returns; they don't remove crashes.
  - Factors have long bad stretches. Nifty500 Value 50 *lost* money over the five years to July 2020. Nifty200 Quality 30 has returned 16.6% a year since 2005, but only 7.0% a year over the five years to October 2026.
- **Published edges shrink.** Across 97 published signals, returns were 58% lower after publication (McLean & Pontiff 2016).

**How a score is built.** Raw numbers can't be added together: a ROCE in %, a debt ratio and an EV/EBIT are different units. So each number is converted into "how unusual is this company compared with its sector?" using a **z-score**:

```
z = (company's value − sector average) ÷ sector spread (standard deviation)
```

A z of +2 means "far better than a typical peer", 0 means "typical", and −1 means "somewhat worse". Every measure now speaks the same language, so they can be averaged. Value, quality, momentum and low volatility are then combined into **one** score per company.

## 2. Worked example (*illustrative numbers*)

**z-scores.** In one sector, the average ROCE is 20% and the spread is 8 points:

| Company | ROCE | z |
|---|---|---|
| A | 36% | (36 − 20) ÷ 8 = **+2.0** |
| B | 20% | **0** |
| C | 12% | **−1.0** |

**Why one combined score beats separate lists.** Value and momentum tend to work at different times: in India their monthly returns move slightly in opposite directions, with a correlation of about −0.17. Say Stock P ranks top on value but bottom on momentum, and Stock Q is good, but not the best, on both:

| | Value z | Momentum z | Combined |
|---|---|---|---|
| P | +2.0 | −1.5 | +0.25 |
| Q | +1.0 | +1.0 | **+1.0** |

Running a "value list" and a "momentum list" side by side would hold P in the value list. A combined score prefers Q, which is good on both. For long-only portfolios, research finds the combined approach works better (Fitzgibbons et al. 2017).

**Small groups give unstable scores.** With only 5 companies in a sector, adding or removing one moves everyone's z-score. A score then says more about the list than about the company. That's why a sector needs a minimum number of peers before scoring within it.

## 3. How stockUp uses this

- **Phase 6** turns value, quality, momentum and low-volatility measures into sector-relative z-scores and combines them into one score. Weights and the minimum peer count live in config and are part of the rules hash.
- **Phase 7** tests the score honestly. It must beat the Nifty 500 TRI after costs **and** beat the matching NSE factor index on the same rules. If it can't, the right answer is to buy that index fund, and that counts as a success ([SPEC §1](../SPEC.md)).

## 4. The beginner mistake

**Treating a score as truth.** A score summarises a few numbers, compared with whoever else is in the sector. It tells you what to *look at* first, not what to *buy* blindly. A high score hiding a value trap (Lesson 07's Suzlon) is worth less than it looks.

**Quitting a factor after three bad years.** Long bad stretches are normal. They're also part of why factors keep working: many people give up during the bad years.

## 5. Self-check

1. A company's debt-to-equity z-score within its sector is −2.0, and lower debt is better. What does that tell you?
<details><summary>Answer</summary>It has far <i>less</i> debt than a typical peer: two spreads below the sector average. Direction matters. For "lower is better" measures, the code flips the sign before combining, so a low-debt company scores positively.</details>

2. Why does a z-score need a minimum number of companies in the sector?
<details><summary>Answer</summary>With very few companies, the average and the spread are unreliable, and adding or removing one company shifts everyone's score. The score would then reflect the list, not the company.</details>

3. Value investing did badly for several years. Does that prove it doesn't work?
<details><summary>Answer</summary>No. Factors are long-run averages with long bad stretches, and a few years prove little either way. Your own first years of results with stockUp will be mostly noise for the same reason. A later lesson, on skill vs luck, shows how many years it takes to tell the difference.</details>
