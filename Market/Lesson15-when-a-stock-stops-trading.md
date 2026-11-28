# Lesson 15: When a stock stops trading: renames, mergers, delisting, liquidation

Builds on [Lesson 12 (survivorship)](Lesson12-why-backtests-lie.md) and [Lesson 13 (corporate actions)](Lesson13-prices-splits-total-return.md). It arrives with Phase 2, which gives every vanished stock its real ending. **Not investment advice.** Numbers marked *illustrative* are made up.

## 1. The idea

A symbol can disappear from the daily price file for very different reasons. What happens to the shareholder's money depends entirely on which one it is:

| What happened | What a shareholder gets |
|---|---|
| **Rename / symbol change** | Nothing changes. Same company, same shares, a new label (e.g. IBREALEST became EMBDL in July 2024) |
| **Merger (amalgamation)** | Shares of the buying company, at a fixed **swap ratio**. When HDFC Ltd merged into HDFC Bank in July 2023, each 25 HDFC shares became 42 HDFC Bank shares |
| **Voluntary delisting** | Cash. The promoter buys out the public at an **exit price** set by a reverse book-building auction (SEBI Delisting Regulations). Usually at or above the last market price |
| **Compulsory delisting** | Usually close to nothing. The exchange expels the company for breaking its rules. Its shares can no longer be sold on the exchange. A valuer fixes a "fair value" the promoter should pay, but in practice shareholders often recover little |
| **Liquidation / insolvency** | Usually nothing. In an insolvency process, lenders are paid first and shareholders last |
| **Suspension** | Trading stops for now. It may resume, or turn into a delisting years later. Meanwhile you can't sell |

NSE's own list of delisted companies (`delisted.csv`, downloaded 28 Nov 2026) has 329 entries since 2002: **137 compulsory, 99 liquidation, 92 voluntary**. So about two in three delistings are the bad kind, where money is mostly lost.

## 2. Worked ₹ example (*illustrative numbers*)

A backtest held ₹1 lakh in each of four stocks that vanished during the test:

| Stock | Last traded price vs purchase | What really happened | Lazy backtest ("last price") | Honest backtest |
|---|---|---|---|---|
| A | +10% | Rename | ₹1.10 L, but then wrongly treated as sold | ₹1.10 L and **still held** under its new symbol |
| B | +30% | Merger, 1 B → 2 shares of C | ₹1.30 L | Becomes C shares, follows C from then on |
| C | −20% | Voluntary delisting at an exit price 15% above the last price | ₹0.80 L | ₹0.92 L in cash |
| D | −60% | Compulsory delisting | **₹0.40 L** | **₹0**: you could never sell them |

The lazy version books ₹40,000 for stock D that nobody could ever collect. Across many years, these ghost values add up, and they make the strategy look safer than it was. The worst stocks are exactly the ones that vanish.

## 3. How stockUp uses this

- **Every security has an ending.** Phase 2 gives each security that stops trading an ending: renamed (the history continues), merged (into which security, at what ratio), delisted voluntarily (cash), delisted compulsorily or liquidated, or still unexplained. Phase 2's gate is that **every vanished symbol resolves**.
- **Where the endings come from.** NSE's symbol-change and name-change lists, its delisted list, and the corporate-action file. The exchange's own records, never a guess from the price chart.
- **The conservative rule.** When the money a shareholder really received is unknown, stockUp assumes the worse outcome. The values are in `config/config.yaml` under `endings.values`:
  - a voluntary delisting ends at the **last traded price**, because the exit price is usually higher;
  - a merger also ends at the last price, because the market already prices the swap ratio in;
  - compulsory delisting, liquidation and suspension end at **zero**, because nobody can sell those shares;
  - a company back after years under a new name (often after insolvency) ends at zero for the old holders;
  - the **same company under a new ISIN** after a trading pause (a consolidation or capital reduction) is *reissued*. It keeps its value only when the new price is the old one times a plain share-count change: SEINVEST's ₹1 → ₹10 consolidation of 2011 reopened at 10.5× its last price. When nothing fits, it ends at zero. Ruchi Soya came back after an insolvency plan at 4.8× its last price, which is no plain change, and NSE's files don't say what old holders kept;
  - an ending with no record is **unexplained**. It is counted and valued at zero, never quietly given a price.
- **Only shares are judged.** Rights entitlements end by design within weeks, and funds aren't in the stock universe, so neither gets an ending.
- **The known gap: mergers.** In a merger, NSE's notice usually sits under the *buyer's* symbol, so the absorbed company often has no record of its own (Mindtree into LTIMindtree, Tata Metaliks into Tata Steel). Until a merger list is added, those count as unexplained and end at zero. That's too pessimistic for them, since absorbed companies are usually bought at a premium.
- **NSE's delisted list stops in November 2020.** After that, endings come from merger notices and from whether the company is still on NSE's list of listed companies.
- **Before 2011 renames looked like deaths.** Price files had no ISIN, so a pre-2011 rename appeared as one company dying and a new one being born. The symbol-change list joins the two histories back together.

## 4. The beginner mistake

**"It's delisted, so I'll get the last price."** Only a voluntary delisting pays out, and only through the exit offer. After a compulsory delisting there is usually no buyer at all.

**Reading a vanished symbol as a dead company.** It may simply have a new name, or now be part of the company that bought it. Check the exchange's announcements before deciding what happened.

**Holding a suspended stock "until it comes back".** Most companies suspended for not filing results or not paying listing fees never come back.

## 5. Self-check

1. You own 100 shares of X. X merges into Y at a swap ratio of 3 Y shares for every 5 X shares. What do you own afterwards?
<details><summary>Answer</summary>60 shares of Y (100 × 3 ÷ 5). Your X shares are cancelled. The value should be about the same on the day, because the market priced X using the swap ratio.</details>

2. A stock in your backtest was compulsorily delisted. Its last traded price was ₹12, and you bought it at ₹40. What final value should an honest backtest use?
<details><summary>Answer</summary>Zero, unless there's a record of a payout. After a compulsory delisting the shares can't be sold on the exchange, so ₹12 was never collectable. Using ₹12 would hide most of the loss.</details>

3. In 2008 the symbol ABCLTD stops appearing in the price file, and a new symbol ABCIND starts the next day at almost the same price. Why might a naive system get this badly wrong?
<details><summary>Answer</summary>It's probably a rename. Before 2011 the files had no ISIN to link the two, so a naive system sees one company die (selling it at the last price) and a "new" company with no history (no momentum, no track record). The symbol-change list shows it's the same company and joins the two histories.</details>
