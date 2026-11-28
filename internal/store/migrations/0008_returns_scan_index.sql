-- `stockup returns build` reads every price in security order. Through the primary key
-- alone, each row costs a jump into the table (2½ minutes for 8.7 million rows); this
-- index holds everything the build needs, so the scan reads one index in order.
CREATE INDEX prices_daily_scan ON prices_daily(security_id, trade_date, raw_file_id, open, close);
