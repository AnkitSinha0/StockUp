-- Adjustments and returns (package returns). Derived from prices and bundle contents,
-- so both tables are emptied and rebuilt as a whole by `stockup returns build`.
-- Raw prices are never changed; see Market/Lesson13.

-- One row per security and ex-date: what a holder's position did that day.
CREATE TABLE adjustments (
    security_id      INTEGER NOT NULL REFERENCES securities(security_id),
    ex_date          TEXT    NOT NULL CHECK (date(ex_date) IS ex_date),
    -- Multiplier on the number of shares held: 2.0 after a 1:1 bonus, 5.0 after a ₹10 → ₹2
    -- split, 0.1 after a ₹1 → ₹10 consolidation, 1.0 when only a dividend.
    share_factor     REAL    NOT NULL CHECK (share_factor > 0),
    -- Cash per share held before the ex-date. NULL with dividend_unknown = 1 when a
    -- dividend was announced without an amount.
    dividend_paise   INTEGER CHECK (dividend_paise IS NULL OR dividend_paise > 0),
    dividend_unknown INTEGER NOT NULL CHECK (dividend_unknown IN (0, 1)),
    -- Action kinds announced that day but not adjusted for (rights, scheme), comma list.
    unadjusted       TEXT,
    source           TEXT    NOT NULL CHECK (source IN ('notice', 'inferred')),
    -- Did the price move as the share factor says? (open on the ex-date ÷ previous close)
    --   confirmed: yes; exchange_flag: NSE's own ex-bonus flag (XB...) on that day says
    --   so, whatever the price did; mismatch: it moved as if nothing happened (not
    --   applied); ambiguous: too small a factor to tell; no_price: no trade around the
    --   date; not_checked: share factor 1.
    check_status     TEXT    NOT NULL CHECK (check_status IN ('confirmed', 'exchange_flag', 'mismatch', 'ambiguous', 'no_price', 'not_checked')),
    observed_ratio   REAL,
    applied          INTEGER NOT NULL CHECK (applied IN (0, 1)),
    available_at     INTEGER NOT NULL, -- when the market could know (the notice's, or the ex-date's close if inferred)
    PRIMARY KEY (security_id, ex_date)
) STRICT;

-- Daily returns from one trading day of a security to its next.
-- total_return = (close × share factors + dividends) ÷ previous close − 1.
CREATE TABLE returns_daily (
    security_id  INTEGER NOT NULL REFERENCES securities(security_id),
    trade_date   TEXT    NOT NULL CHECK (date(trade_date) IS trade_date),
    prev_date    TEXT    NOT NULL CHECK (date(prev_date) IS prev_date),
    price_return REAL    NOT NULL,
    total_return REAL    NOT NULL,
    -- Bits: 1 a dividend of unknown amount went ex in this period; 2 an action that
    -- isn't adjusted for (rights, scheme) or failed its price check; 4 the stock didn't
    -- trade for a long gap before this day; 8 a large move that no recorded action explains.
    flags        INTEGER NOT NULL CHECK (flags >= 0),
    PRIMARY KEY (security_id, trade_date)
) STRICT, WITHOUT ROWID;
CREATE INDEX returns_daily_date ON returns_daily(trade_date);
