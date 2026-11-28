# Lesson 14: Indices and benchmarks: why TRI, and what a factor index is

Builds on [Lesson 08 (factors)](Lesson08-factors-scoring.md) and [Lesson 13 (total return)](Lesson13-prices-splits-total-return.md). It arrives with Phase 2, which downloads index data. **Not investment advice.** Numbers marked *illustrative* are made up.

## 1. The idea

**An index is a rule for a basket of stocks.** "The 50 biggest companies on NSE, each weighted by its free-float market value" is the **Nifty 50**. The index number is the value of that basket, scaled so that it started at a round number (1,000 for the Nifty 50 in 1995). The basket is reviewed twice a year: companies that shrink drop out, and companies that grow come in.

- **Market cap** = share price × number of shares. It's what the whole company is worth on the market.
- **Free float** = the shares the public can actually trade, which excludes the promoter's (founder family's) stake. Indices weight by free-float market cap, so a company whose promoter holds 75% counts for less than its total size suggests.
- **Nifty 500** = the 500 biggest companies, covering most of the market's value. It's stockUp's main benchmark, because stockUp picks from a wide universe, not only giants.

**Price index vs Total Return Index (TRI).** The ordinary Nifty number you see on the news is a **price index**: it ignores dividends. The **TRI** assumes every dividend is reinvested into the basket on its ex-date. The gap is roughly the market's dividend yield every year, about 1–1.5 points for the Nifty historically, and it compounds.

**A factor index** is an index whose rule picks stocks by a factor (Lesson 08) instead of size alone. NSE publishes many: *Nifty200 Momentum 30* (the 30 strongest trends among the top 200), *Nifty500 Value 50*, *Nifty200 Quality 30*, *Nifty Alpha Low-Volatility 30*. Index funds and ETFs track several of them cheaply.

**Why this matters to stockUp.** A **benchmark** is what you would have earned with no skill at all. Two are free to buy:
1. the whole market (a Nifty 500 index fund), and
2. a rules-based factor index (a momentum or value ETF).

stockUp only earns its keep if it beats **both**, after costs and taxes. Otherwise the honest answer is "buy the index fund".

## 2. Worked ₹ example (*illustrative numbers*)

**Price index vs TRI over 20 years.** Suppose the price index grows 11% a year and dividends add 1.3% a year.

| | Growth per year | ₹1 lakh after 20 years |
|---|---|---|
| Price index | 11.0% | 1.11²⁰ ≈ **₹8.06 lakh** |
| TRI | 12.3% (11.0 + 1.3) | 1.123²⁰ ≈ **₹10.2 lakh** |

The "small" 1.3 points became about ₹2 lakh, a quarter of the price-index result.

**Beating the wrong benchmark.** A stockUp backtest returns 13% a year:

| Compared with | Return | Verdict |
|---|---|---|
| Nifty 500 price index | 11.0% | "+2 points, it works!" (wrong comparison) |
| Nifty 500 TRI | 12.3% | +0.7 points, before costs and taxes |
| Momentum factor index TRI | 14.0% | **−1 point**: a cheap ETF did better |

Same backtest, three different conclusions. Only the last two comparisons are fair, and the last one is the one that decides.

## 3. How stockUp uses this

- **Index closes since 2010** come from NSE's daily "PR" bundle (the `pd` file), the same archive as the price files. NSE renamed its indices over the years ("S&P CNX Nifty" in 2010 is today's "Nifty 50"), so each index gets one stable internal id with dated names, the same way stocks do.
- **TRI history** (Nifty 50, Nifty 500 and the factor indices) is published by NSE's index company on niftyindices.com. stockUp imports it from files you download there. It is never redistributed.
- **The Phase 7 gate** compares the strategy against Nifty 500 TRI **and** the matching factor index TRI, over the same dates and after modelled costs. If either wins, the report says to buy the index, and that counts as a successful, honest result.
- **The universe is not an index.** NSE doesn't publish past index member lists for free, and using today's members to test the past is survivorship bias (Lesson 12). So stockUp rebuilds its own universe for each past date from that day's price file.

## 4. The beginner mistake

**Comparing with the price index.** Your portfolio's return includes the dividends you received. The price index's doesn't, so the comparison flatters you by about a point and a half every year.

**Comparing with a benchmark that takes different risks.** A portfolio of small companies "beating" the Nifty 50 in a year when small caps boomed shows nothing about skill. Compare like with like: a broad-market portfolio with Nifty 500, a momentum strategy with the momentum index.

**Thinking a factor index is safe.** Every single-factor index has had drawdowns of 55–73%, close to the market's own (research report). Factors change *which* stocks you own, not whether a crash hits you.

## 5. Self-check

1. The Nifty 50 price index rose 10% this year and its dividend yield was 1.4%. Roughly what did the Nifty 50 TRI return?
<details><summary>Answer</summary>About 11.4%. The TRI is the price change plus reinvested dividends (a little more than the simple sum, because the reinvested dividends also grow during the year).</details>

2. A momentum strategy returned 15% a year in a backtest, Nifty 500 TRI returned 12% and Nifty200 Momentum 30 TRI returned 16%, all after costs. What should you do?
<details><summary>Answer</summary>Buy the momentum index fund. The strategy beat the market but lost to a cheap, rules-based fund doing the same kind of thing, so its extra complexity added nothing.</details>

3. Why doesn't stockUp simply test its rules on "the stocks in today's Nifty 500"?
<details><summary>Answer</summary>Today's list contains only the survivors: companies that grew enough to be in the index now. The ones that collapsed or were delisted over the years are missing, so the test would quietly skip the disasters (survivorship bias, Lesson 12). stockUp rebuilds the universe for each past date from that day's price file instead.</details>
