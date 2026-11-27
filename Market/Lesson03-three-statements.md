# Lesson 03: Reading the three financial statements

**Not investment advice.** Numbers marked *illustrative* are made up to show the arithmetic.

## 1. The idea

Every listed company publishes three statements. Together they answer three questions:

| Statement | Question it answers | Time it covers | Analogy |
|---|---|---|---|
| **Profit & loss (P&L)** | Did the business make money this year? | A period (a quarter, a year) | Your salary minus your expenses for the year |
| **Balance sheet** | What does it own and owe, right now? | A moment (e.g. 31 March) | A photo of your bank balance, house and loans on one day |
| **Cash flow** | Where did the actual cash come from and go? | A period | Your bank statement |

**The P&L, top to bottom.**
1. Start with **sales** (revenue).
2. Subtract the costs of running the business (raw materials, salaries, rent and so on). That gives **operating profit**.
3. Add **other income** (e.g. interest earned on cash) and subtract **depreciation** (the yearly wear-and-tear charge on machines). That gives **EBIT**, earnings before interest and tax.
4. Subtract interest. That gives **PBT**, profit before tax.
5. Subtract tax. That gives **net profit**.

**The balance sheet has two sides that must be equal.**

```
Where the money came from          What the money bought
(liabilities + equity)             (assets)
  Owners' money (equity)             Factories, machines (net block)
  Borrowings (debt)                  Projects under construction (CWIP)
  Other liabilities (suppliers...)   Investments, cash, receivables, inventory
───────────────────────────        ───────────────────────────
  Total               =              Total
```

Every rupee the company owns came from somebody, so both sides describe the same money. A data file whose two totals differ has a parsing error.

**Cash flow comes in three buckets.**
- **CFO (cash from operations):** cash the business actually collected minus cash it paid out. This is the reality check on profit.
- **CFI (cash from investing):** usually negative, because it's money spent on new machines and buildings.
- **CFF (cash from financing):** borrowing, repaying debt, paying dividends, issuing shares.

**Why profit and cash differ.** Profit is recorded when a sale is *made*. Cash arrives when the customer *pays*. If customers pay late, profit looks fine while cash doesn't arrive. In small doses that's normal. In large doses it's a warning sign, and sometimes the profits were never real.

## 2. Worked example (*illustrative numbers*, ₹ crore)

| P&L FY2025 | | Balance sheet 31 Mar 2025 | | Cash flow FY2025 | |
|---|---|---|---|---|---|
| Sales | 1,000 | Equity | 600 | CFO | 115 |
| − Operating costs | 820 | Borrowings | 100 | CFI | −60 |
| + Other income | 10 | Other liabilities | 200 | CFF | −40 |
| − Depreciation | 30 | **Total** | **900** | | |
| **= EBIT** | **160** | Net block + CWIP | 400 | | |
| − Interest | 10 | Investments | 100 | | |
| **= PBT** | **150** | Receivables | 150 | | |
| − Tax | 38 | Inventory | 120 | | |
| **= Net profit** | **112** | Cash & bank | 130 | | |
| | | **Total** | **900** | | |

Read it as a story:
- The company sold ₹1,000 cr and kept ₹112 cr as profit, an 11.2% net margin.
- It collected ₹115 cr in operating cash, slightly *more* than its profit, which is healthy.
- It owes ₹100 cr against ₹600 cr of owners' money, which is modest debt.

## 3. How stockUp uses this

- **Phase 3** reads these statements from the companies' official **XBRL** filings on NSE (Lesson 09). Each number keeps the date and time it became public.
- **Phase 6** builds the quality and value scores from lines across all three statements:
  - **P&L only:** margins, growth, and how much profit comes from "other income".
  - **P&L + balance sheet:** ROCE, debt-to-equity (Lesson 04).
  - **P&L + cash flow:** cash conversion, i.e. CFO compared with profit over several years.
- **A known limit:** in NSE's XBRL filings, balance sheets appear only twice a year. A moatscan survey also found official balance-sheet data only from about FY2023 onward. So stockUp's balance-sheet history is short, and the code says "missing" rather than guessing.

## 4. The beginner mistake

**Looking only at net profit.** Net profit is the easiest number to flatter, through one-time gains, aggressive revenue recognition or capitalising costs. Cash flow is much harder to fake for years on end. Professionals always ask whether the profit is turning into cash (Lesson 04).

## 5. Self-check

1. A company shows rising profit for 3 years, but CFO is near zero each year. What should you suspect first?
<details><summary>Answer</summary>Profit isn't turning into cash. Customers may not be paying (receivables piling up), or inventory may be building up unsold. In the worst case, the revenue isn't real. Check whether receivables and inventory are growing faster than sales.</details>

2. Why must the two sides of a balance sheet always be equal?
<details><summary>Answer</summary>Every rupee the company owns (assets) came from somewhere: owners, lenders, or others it owes (liabilities and equity). It's the same money described from two sides.</details>

3. Is a negative CFI (cash from investing) bad?
<details><summary>Answer</summary>Usually not. It means the company is spending on assets (factories, machines) to grow. What matters is whether those investments later earn a good return, which is what ROCE measures (Lesson 04).</details>
