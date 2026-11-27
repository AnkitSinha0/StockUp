# Lesson 01: How investors actually make money

**Not investment advice.** Numbers marked *illustrative* are made up to show the arithmetic.

## 1. The idea

A **share** is a small piece of ownership in a business. If a company has 10 crore shares and you own 1, you own one ten-croreth of everything it earns, for as long as you hold it.

Over the long run, a stock's return comes from exactly **three** sources:

```
total return ≈ earnings growth  +  change in valuation  +  dividends
               (the business)      (the mood)              (cash paid out)
```

- **Earnings growth.** The company makes more profit each year. This is the only part the *business* delivers, and the only part you can study in its numbers.
- **Change in valuation.** This is what the market is willing to pay for each ₹1 of profit, the **P/E ratio** (price ÷ earnings per share). A P/E of 20 means investors pay ₹20 for every ₹1 of yearly profit. The P/E moves with mood, interest rates and fashion. Over 5–10 years it can add to your return or eat it.
- **Dividends.** Profit the company pays out to you in cash. For growing Indian companies this is usually the smaller part.

**Why long-term owning is positive-sum.** Businesses create new profit every year, so owners as a group get richer as companies grow. Short-term trading is different: when one trader wins on a price wiggle, another trader loses, and both pay brokerage and tax. Before costs, trading is roughly zero-sum. After costs, it's negative-sum. That's why stockUp holds stocks for months to years and never trades intraday ([SPEC §2](../SPEC.md)).

## 2. Worked example (*illustrative numbers*)

A company earns ₹100 crore profit and has 10 crore shares:

- **EPS** (earnings per share) = ₹100 cr ÷ 10 cr = **₹10**
- The market pays a P/E of 20, so **price = 20 × ₹10 = ₹200**

For the next 5 years the business grows profit 12% a year, which is a good business doing well:

- EPS after 5 years = ₹10 × 1.12⁵ = **₹17.62**

Here are three futures for the *same* business with the *same* growth. Only the mood changes:

| P/E in 5 years | Price | Your yearly return (CAGR) |
|---|---|---|
| Falls to 15 (mood worse) | 15 × 17.62 = ₹264 | **5.7%** |
| Stays 20 | 20 × 17.62 = ₹352 | **12.0%** |
| Rises to 25 (mood better) | 25 × 17.62 = ₹441 | **17.1%** |

The business did exactly the same thing in all three rows. Your result ranged from 5.7% to 17.1% a year, and it depended only on the price you paid compared with the price you sold at. **A great company and a great investment are not the same thing.** The price you pay decides which one you get.

**Compounding** is why small differences matter. Here is ₹1,00,000 left for 20 years:

| Yearly return | After 20 years |
|---|---|
| 10% | 1.10²⁰ = 6.73× → ₹6.73 lakh |
| 12% | 1.12²⁰ = 9.65× → ₹9.65 lakh |

Two percentage points a year becomes **₹2.9 lakh more**, about 43% more money. The same arithmetic is why costs and taxes matter so much: losing a point here and a point there compounds against you.

## 3. How stockUp uses this

| Return source | What stockUp looks at | When |
|---|---|---|
| Earnings growth | Whether profit is high, steady and backed by cash (quality), not just fast (Lessons 04–05) | Phase 6, composite score |
| Valuation | Whether the price is cheap compared with earnings and cash flow, against companies in the same sector (Lesson 07) | Phase 6, composite score |
| Dividends | Counted in returns through the **total return index** (TRI) benchmark and credited in the paper ledger on the ex-dividend date | Phases 2 and 8 |

stockUp's ranking mixes "good business" and "fair price" into one score, so a great company at a silly price doesn't rank first.

## 4. The beginner mistake

**Buying a famous, high-quality company at any price because "it's a good stock."** If the P/E is already very high, the mood has nowhere to go but sideways or down. The business can grow perfectly for years while your investment goes nowhere, as in the top row of the table, and the cost is years of 0–5% returns while an index fund did better.

A second mistake is thinking a rising price *means* the business is improving. Price can rise on mood alone, when the P/E goes up, and it can fall back the same way.

## 5. Self-check

1. Name the three sources of a stock's long-term return. Which one does the business control?
<details><summary>Answer</summary>Earnings growth, change in valuation (P/E), and dividends. The business controls earnings growth (and how much it pays out as dividends). Valuation is the market's mood.</details>

2. A company's profit doubles over 5 years, but its P/E falls from 40 to 20. Roughly what happened to the share price?
<details><summary>Answer</summary>Nothing. Price = P/E × EPS, so twice the earnings at half the multiple gives the same price: five years of excellent business growth and zero return apart from dividends. This is what overpaying looks like.</details>

3. Why is short-term trading negative-sum but long-term owning positive-sum?
<details><summary>Answer</summary>Trading gains come from other traders' losses on price moves, so before costs they cancel out, and brokerage, taxes and spreads make the total negative. Long-term owners share in the new profit the businesses create each year, which wasn't taken from anyone.</details>
