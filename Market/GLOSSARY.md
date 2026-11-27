# Glossary

Every stock-market term the stockUp code or lessons use, in plain words. A term is added the first time it appears. **Not investment advice.**

| Term | Meaning | Lesson |
|---|---|---|
| **available_at** | The moment the public could first know a fact, e.g. when NSE broadcast a company's results. A backtest at time T may use only facts with `available_at ≤ T`. | [01](Lesson01-why-backtests-lie.md) |
| **Backtest** | Running your rules on past data to see what would have happened. Honest only if each past day sees exactly what investors could see that day. | [01](Lesson01-why-backtests-lie.md) |
| **Bhavcopy** | NSE's official end-of-day file: open, high, low, close and volume for every security that traded that day, including ones later delisted. | [01](Lesson01-why-backtests-lie.md) |
| **Broadcast time** | The timestamp NSE prints when a company's filing goes public, in India time. stockUp uses it as `available_at`. | [01](Lesson01-why-backtests-lie.md) |
| **BSE code** | A 6-digit number identifying a security on the BSE, e.g. 532540. | — |
| **Corporate action** | Something a company does that changes its shares or pays holders: split, bonus, dividend, rights issue, merger, demerger. | [01](Lesson01-why-backtests-lie.md) |
| **Delisting** | A stock stops trading on the exchange, after a buyout, a merger, bankruptcy or a regulator's order. Its history must stay in a backtest. | [01](Lesson01-why-backtests-lie.md) |
| **Demerger** | One company splits into two listed companies; shareholders get shares of both. | — |
| **IST** | India Standard Time, UTC+05:30, no daylight saving. All NSE times are IST. | — |
| **ISIN** | A 12-character international security code, e.g. INE467B01029 (TCS). `IN` is the country, and the last digit is a check digit that catches typos. It can change after a split. | [01](Lesson01-why-backtests-lie.md) |
| **LODR** | SEBI's Listing Obligations and Disclosure Requirements rules. Regulation 33 gives companies 45 days after a quarter and 60 days after the year to publish results. | [01](Lesson01-why-backtests-lie.md) |
| **Look-ahead bias** | Using a number before it was public, which makes a backtest look smarter than anyone could have been. | [01](Lesson01-why-backtests-lie.md) |
| **NSE symbol (ticker)** | The short name a stock trades under on NSE, e.g. TCS. It can be renamed, and an old one can be reused by a new company. | [01](Lesson01-why-backtests-lie.md) |
| **Paise** | ₹1 = 100 paise. stockUp stores ledger money in whole paise so sums are exact. | — |
| **Point-in-time (PIT) data** | Data stored with when it became known, so you can ask "what did we know on date T?". | [01](Lesson01-why-backtests-lie.md) |
| **Restatement** | A company correcting previously published numbers. Investors at the time saw the old numbers. | [01](Lesson01-why-backtests-lie.md) |
| **Stock split** | One share becomes several (e.g. ₹10 face value → two ₹5 shares). The price per share drops but the value of your holding doesn't. | — |
| **Survivorship bias** | Testing only on companies that still exist today, which leaves out the failures and inflates results. | [01](Lesson01-why-backtests-lie.md) |
| **Ticker reuse** | An exchange gives a dead company's symbol to a new, unrelated company. | [01](Lesson01-why-backtests-lie.md) |
| **XBRL** | The machine-readable format companies use to file financial results with NSE/BSE. | [moatscan 09](../../moatscan/JIT/Market/Lesson09-filings.md) |
