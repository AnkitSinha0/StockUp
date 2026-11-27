# Lesson 11: Same company, same year, different numbers

**Not investment advice.** The examples compare moatscan's Screener exports with the companies' own NSE filings for FY2026, checked on 6 Oct 2026.

## 1. The idea

You'd expect "ITC's sales in FY2026" to be one number. It isn't. The company files one set of figures. Data websites (Screener, Tickertape, Moneycontrol) then **adjust** them so companies are easier to compare. Both sets are honest; they answer slightly different questions.

stockUp reads **only the companies' own filings**, so it has to make these adjustments itself and write down how it made them. The adjustments that matter most:

| Adjustment | Plain meaning | Why it matters |
|---|---|---|
| **Excise duty** | A tax the government charges on certain goods (cigarettes, fuel). The company collects it and passes it on | Counting the tax as "sales" makes the business look bigger and its margins smaller |
| **Exceptional / one-off items** | A gain or loss that won't repeat: selling a business, a legal settlement, a write-off | One-offs make an ordinary year look like a boom or a collapse |
| **Discontinued operations** | A business the company has sold or split off, shown on a separate line | Whether it's included changes "profit" a lot in the year of the sale |
| **Reclassifying costs** | E.g. a lending arm's interest cost sitting inside "other expenses" | Changes interest coverage (Lesson 04) completely |
| **Leases as debt** | Rent you're committed to paying for years looks a lot like a loan | Some count lease liabilities as debt and some don't |
| **Consolidated vs standalone** | The parent plus all subsidiaries, or the parent alone | Reliance's standalone figures leave out Jio and Retail |
| **Restated history** | After selling a business, a company re-presents last year without it | The filing from that year still shows the original |

**The rule:** before comparing two numbers, make sure they mean the same thing. Most "huge differences" between sources are differences in definition, not errors.

## 2. Worked example (real data, FY2026, ₹ crore)

**ITC: excise duty.** Official sales are ₹89,913 cr; Screener shows ₹78,868 cr. The gap is exactly ₹11,045 cr, the "Excise Duty" line in ITC's own filing. Profit before tax is about the same (₹27,656 cr official vs ₹28,033 cr on Screener). So the margin is:
- on official sales: 27,656 / 89,913 = **30.8%**
- on sales without excise: 28,033 / 78,868 = **35.5%**

Same company, roughly the same profit, and a margin about 5 points apart.

**ITC: a one-off.** In FY2025, ITC split off its hotels business (ITC Hotels). Here is its profit before tax:

| | FY2025 | FY2026 | Change |
|---|---|---|---|
| One-off folded in (Screener) | ₹41,943 cr | ₹28,033 cr | **−33%** |
| Without the discontinued business (official) | ₹26,817 cr | ₹27,656 cr | **+3%** |

The gap of about ₹15,000 cr matches the filing's "profit from discontinued operations" (₹15,016 cr). Read one way, ITC's profit fell by a third. The ongoing business actually grew 3%.

**L&T: where interest lives.** L&T owns a lending business, and for it interest is a raw material, like steel for a builder. The official filing puts ₹6,995 cr of that interest inside "other expenses". Interest coverage comes out as:
- **3.6×** with that interest counted as interest;
- **10.1×** without it.

One definition says "comfortable"; the other says "watch this".

**TCS: debt that isn't a loan.** Screener shows TCS with ₹11,283 cr of borrowings, but TCS's filing says its borrowings are **₹0**. The gap is very likely lease liabilities (office rent TCS is committed to), but the filings don't show a lease balance to prove it. It remains unexplained, and stockUp will say so rather than guess.

**Standalone vs consolidated.** One of moatscan's six exports (Amara Raja) turned out to be **standalone**. Nobody had said so, but the numbers gave it away: they matched the official standalone filing in 7 of 8 years and the consolidated one in only 4.

## 3. How stockUp uses this

- **One definition, written down.** Each metric has one stated definition: sales **net of excise**, profit **before one-offs and discontinued operations** (for scoring), **consolidated** view, **leases counted as debt** where reported. These definitions are part of the rules.
- **No silent fallback.** A number that can't be put on that definition is stored as missing rather than mixed in.
- **One-offs stay visible.** They're kept on their own line, and a year dominated by one-offs is flagged, so it can't masquerade as growth or collapse (Lessons 05 and 07).

## 4. The beginner mistake

**Comparing a number from one source with a number from another.** "Company A has a 35% margin on one website, Company B has 31% in its annual report, so A is better" might only mean one source took excise out of sales and the other didn't. The same goes for growth: a one-off in last year's profit can make an ordinary year look like a collapse or a boom.

A second mistake is **mixing consolidated and standalone.** A parent's standalone profit can look tiny next to the group's consolidated profit, or huge if the subsidiaries lose money. Always check which view you're looking at.

## 5. Self-check

1. A cigarette company reports ₹100 cr of sales including ₹30 cr of excise, and ₹20 cr of profit. What's its margin on gross sales, and on sales net of excise?
   <details><summary>Answer</summary>Gross: 20 / 100 = 20%. Net: 20 / 70 ≈ 28.6%. It's the same business, so only compare margins on the same definition.</details>

2. A company's profit jumps 60% in a year in which it sold a factory. What should you look at before getting excited?
   <details><summary>Answer</summary>The exceptional-items and discontinued-operations lines. If the jump is the gain on the sale, the business didn't grow, and the next year will probably "fall" back to normal.</details>

3. Why does stockUp use only official filings, even though websites have cleaner, longer histories?
   <details><summary>Answer</summary>Official filings carry the time each number became public, they keep the original version alongside corrections, and they include companies that later died. Website histories usually show today's restated numbers, with no publish dates and often only surviving companies. That makes a backtest look better than reality (Lesson 12). The cost is a shorter history, roughly from 2018.</details>
