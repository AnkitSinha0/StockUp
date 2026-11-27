# Lesson 06: Moats: why some companies stay profitable

**Not investment advice.** The real numbers here come from Screener exports downloaded for moatscan in October 2026.

## 1. The idea

In a normal market, high profits attract competitors. They copy the product and cut prices, and profits fall back to ordinary levels. A **moat**, named after the water ditch around a castle, is whatever stops that from happening. Without one, today's high ROCE (profit per ₹100 used in the business, Lesson 04) is temporary.

There are five common kinds:

| Moat | Plain meaning | What it looks like |
|---|---|---|
| **Brand** | Customers pay more, or choose it without thinking | A household name that can raise prices without losing buyers |
| **Cost advantage** | It makes the product cheaper than anyone else can | Huge scale, a better process, cheaper raw materials |
| **Switching costs** | Leaving is painful or risky for the customer | A bank's core software, a supplier built into a factory's process |
| **Network effect** | Each new user makes it more valuable for the others | A marketplace, an exchange, a payment network |
| **Licence or regulation** | The law limits who can compete | Licences, spectrum, approvals that take years |

**The numbers can hint at a moat, but can't prove one.** A moat shows up as a **high ROCE that stays high for many years**, even though competitors have every reason to attack. The *reason* for it can only come from reading the annual report and understanding the industry: which moat it is, and whether it's getting stronger or weaker.

## 2. Worked example (real numbers)

| Company | ROCE ≥ 15% in | 5-year avg ROCE | What the numbers say |
|---|---|---|---|
| TCS | 9 of 9 years | 60.6% | Something has kept returns very high for a decade. Possible reasons to check: long client relationships, the cost and risk for clients of switching IT providers, reputation |
| ITC | 9 of 9 years | 41.4% | The same signal. Possible reasons: brands, distribution reach, regulation limiting new entrants in its main business |
| Amara Raja | 9 of 9 years, but falling (25% → 17%) | 17.7% | Still above 15%, but trending down. Is competition eroding the moat, or are new investments not earning yet? |
| Reliance | 0 of 9 years | 10.7% | Returns aren't high in these numbers. Its strengths (scale, very large projects) don't show up as high ROCE |
| Suzlon | 3 of 9 years | not meaningful | Strong recent years after a near-bankruptcy. A *recovery* isn't a moat until it lasts |

These are questions to investigate, not conclusions.

**Evidence from India.** "Coffee Can" investing (Ambit, later Marcellus) is a published rule. It buys only companies with revenue growth of at least 10% **and** a ROCE of at least 15% in **every one** of the last ten years, then holds them. The "every year" condition is the moat test: it removes cyclical businesses that look great at the top of their cycle. The managers' own live portfolio returned 16.9% a year against 15.2% for the Nifty 50 TRI to March 2024. Its worst fall was −17% against −29% for the index. These are self-reported figures from one manager over about seven years, so treat them as encouraging, not proof.

## 3. How stockUp uses this

- **ROCE stability over many years** (the numeric moat hint) is part of the quality score, compared within each sector (Phase 6). A Coffee Can–style "every year" test is a candidate rule for the Phase 7 backtest.
- **The moat itself is your call.** The code can measure the result (steady high returns), but not the cause. For any stock the engine ranks highly, you write down in one sentence why customers would stay if a well-funded competitor arrived tomorrow.

## 4. The beginner mistake

**Confusing a good product with a moat.** A great product with no moat gets copied, and its profits fall. Ask: *"If a well-funded competitor started tomorrow, why would customers stay?"* If you can't answer in one sentence, there may be no moat.

Also remember that **a moat can shrink.** Technology changes (a new kind of battery, AI changing IT services), regulation changes, or a brand loses relevance. A falling ROCE trend matters even while the level is still high.

## 5. Self-check

1. Company X had a ROCE of 35% last year, but 8–12% in the 8 years before. Moat or not?
<details><summary>Answer</summary>Probably not, or not yet. One good year is more likely a cycle peak or a one-off. A moat shows as <i>sustained</i> high returns; this company passes the 15% line in about 1 of 9 years.</details>

2. Which moat type does a stock exchange most likely have, and what would weaken it?
<details><summary>Answer</summary>A network effect: buyers go where the sellers are, and sellers go where the buyers are. It would weaken if a new competitor with lower fees attracted enough traders, or if regulation forced open competition.</details>

3. Why can't stockUp tell you whether a company has a moat?
<details><summary>Answer</summary>Numbers show the <i>result</i> (high, steady ROCE), not the <i>cause</i>. The cause, and whether it will last, comes from understanding customers, competitors and the industry. That means reading the annual report and doing your own thinking.</details>
