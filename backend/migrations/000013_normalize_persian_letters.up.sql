-- One spelling for symbols and names: Persian ی/ک.
--
-- TSETMC sends Arabic ي/ك. Before this migration the collector and the history
-- backfill stored them as sent, while the daily snapshot converted them, so the
-- same instrument appeared under two spellings. The datasource layer now
-- normalizes at parse time; this migration fixes the rows already stored.
--
-- Idempotent (a second run changes nothing) and transactional. Where two rows
-- collapse to one spelling they are merged; if they cannot be the same
-- instrument, the migration raises an error and nothing is changed.

BEGIN;

-- Mirrors datasource.NormalizeText: Arabic letters and digits, Persian digits
-- and Arabic separators are mapped; zero-width and directional marks (the
-- characters of the first argument that have no counterpart in the second) are
-- removed; surrounding whitespace is trimmed.
CREATE OR REPLACE FUNCTION pg_temp.normalize_fa(s text) RETURNS text
LANGUAGE sql IMMUTABLE AS $$
    SELECT btrim(
        translate(s,
            U&'\064A\0649\0643'
            || U&'\06F0\06F1\06F2\06F3\06F4\06F5\06F6\06F7\06F8\06F9'
            || U&'\0660\0661\0662\0663\0664\0665\0666\0667\0668\0669'
            || U&'\066B\066C'
            || U&'\200C\200B\200D\200E\200F\FEFF\2060',
            U&'\06CC\06CC\06A9'
            || '0123456789'
            || '0123456789'
            || '.,'),
        U&' \0009\000A\000B\000C\000D\0085\00A0')
$$;

-- Block writers (collector, snapshot) while rows are merged.
LOCK TABLE underlyings, underlying_daily_prices, underlying_quotes,
           option_contracts, option_quotes, option_metrics, quote_snapshots,
           strategy_legs, signals, portfolio_trades, backtest_runs
    IN SHARE ROW EXCLUSIVE MODE;

-- 1. Underlyings. Rows with the same normalized symbol are one instrument:
--    keep the row with the most data (then the lowest id) and merge the rest.
DO $$
DECLARE
    dup  record;
    gone underlyings%ROWTYPE;
    kept underlyings%ROWTYPE;
BEGIN
    FOR dup IN
        WITH ranked AS (
            SELECT u.id, pg_temp.normalize_fa(u.symbol) AS norm,
                   (SELECT count(*) FROM underlying_daily_prices p WHERE p.underlying_id = u.id)
                 + (SELECT count(*) FROM option_contracts c WHERE c.underlying_id = u.id)
                 + (SELECT count(*) FROM underlying_quotes q WHERE q.underlying_id = u.id) AS weight
            FROM underlyings u
        ), numbered AS (
            SELECT id, norm,
                   first_value(id) OVER w AS keep_id,
                   row_number()    OVER w AS n
            FROM ranked
            WINDOW w AS (PARTITION BY norm ORDER BY weight DESC, id)
        )
        SELECT id AS drop_id, keep_id, norm FROM numbered WHERE n > 1 ORDER BY norm, id
    LOOP
        SELECT * INTO gone FROM underlyings WHERE id = dup.drop_id;
        SELECT * INTO kept FROM underlyings WHERE id = dup.keep_id;
        IF gone.ins_code <> kept.ins_code THEN
            RAISE EXCEPTION 'underlyings % and % both normalize to "%" but have different ins_code (%, %); resolve by hand',
                kept.id, gone.id, dup.norm, kept.ins_code, gone.ins_code;
        END IF;

        DELETE FROM underlying_daily_prices d
         WHERE d.underlying_id = gone.id
           AND EXISTS (SELECT 1 FROM underlying_daily_prices k
                        WHERE k.underlying_id = kept.id AND k.trade_date = d.trade_date);
        UPDATE underlying_daily_prices SET underlying_id = kept.id WHERE underlying_id = gone.id;

        DELETE FROM underlying_quotes d
         WHERE d.underlying_id = gone.id
           AND EXISTS (SELECT 1 FROM underlying_quotes k
                        WHERE k.underlying_id = kept.id AND k.ts = d.ts);
        UPDATE underlying_quotes SET underlying_id = kept.id WHERE underlying_id = gone.id;

        UPDATE option_contracts SET underlying_id = kept.id WHERE underlying_id = gone.id;
        UPDATE strategy_legs    SET underlying_id = kept.id WHERE underlying_id = gone.id;
        UPDATE signals          SET underlying_id = kept.id WHERE underlying_id = gone.id;
        UPDATE portfolio_trades SET underlying_id = kept.id WHERE underlying_id = gone.id;

        -- Delete first: isin and ins_code are UNIQUE.
        DELETE FROM underlyings WHERE id = gone.id;
        UPDATE underlyings SET
            name     = COALESCE(name, gone.name),
            isin     = COALESCE(isin, gone.isin),
            ins_code = COALESCE(ins_code, gone.ins_code),
            kind     = CASE WHEN kind = 'other' THEN gone.kind ELSE kind END
         WHERE id = kept.id;
        RAISE NOTICE 'merged underlying % into % ("%")', gone.id, kept.id, dup.norm;
    END LOOP;
END $$;

UPDATE underlyings
   SET symbol = pg_temp.normalize_fa(symbol),
       name   = pg_temp.normalize_fa(name)
 WHERE symbol IS DISTINCT FROM pg_temp.normalize_fa(symbol)
    OR name   IS DISTINCT FROM pg_temp.normalize_fa(name);

-- 2. Option contracts, the same way.
DO $$
DECLARE
    dup  record;
    gone option_contracts%ROWTYPE;
    kept option_contracts%ROWTYPE;
BEGIN
    FOR dup IN
        WITH ranked AS (
            SELECT c.id, pg_temp.normalize_fa(c.symbol) AS norm,
                   (SELECT count(*) FROM option_quotes q WHERE q.contract_id = c.id)
                 + (SELECT count(*) FROM option_metrics m WHERE m.contract_id = c.id) AS weight
            FROM option_contracts c
        ), numbered AS (
            SELECT id, norm,
                   first_value(id) OVER w AS keep_id,
                   row_number()    OVER w AS n
            FROM ranked
            WINDOW w AS (PARTITION BY norm ORDER BY weight DESC, id)
        )
        SELECT id AS drop_id, keep_id, norm FROM numbered WHERE n > 1 ORDER BY norm, id
    LOOP
        SELECT * INTO gone FROM option_contracts WHERE id = dup.drop_id;
        SELECT * INTO kept FROM option_contracts WHERE id = dup.keep_id;
        IF gone.ins_code <> kept.ins_code
           OR (gone.underlying_id, gone.option_type, gone.strike_price, gone.expiry_date)
              IS DISTINCT FROM
              (kept.underlying_id, kept.option_type, kept.strike_price, kept.expiry_date) THEN
            RAISE EXCEPTION 'option contracts % and % both normalize to "%" but are not the same instrument; resolve by hand',
                kept.id, gone.id, dup.norm;
        END IF;

        DELETE FROM option_quotes d
         WHERE d.contract_id = gone.id
           AND EXISTS (SELECT 1 FROM option_quotes k
                        WHERE k.contract_id = kept.id AND k.ts = d.ts);
        UPDATE option_quotes SET contract_id = kept.id WHERE contract_id = gone.id;

        DELETE FROM option_metrics d
         WHERE d.contract_id = gone.id
           AND EXISTS (SELECT 1 FROM option_metrics k
                        WHERE k.contract_id = kept.id AND k.ts = d.ts);
        UPDATE option_metrics SET contract_id = kept.id WHERE contract_id = gone.id;

        UPDATE strategy_legs    SET contract_id = kept.id WHERE contract_id = gone.id;
        UPDATE signals          SET contract_id = kept.id WHERE contract_id = gone.id;
        UPDATE portfolio_trades SET contract_id = kept.id WHERE contract_id = gone.id;

        DELETE FROM option_contracts WHERE id = gone.id;
        UPDATE option_contracts SET ins_code = COALESCE(ins_code, gone.ins_code) WHERE id = kept.id;
        RAISE NOTICE 'merged option contract % into % ("%")', gone.id, kept.id, dup.norm;
    END LOOP;
END $$;

UPDATE option_contracts
   SET symbol = pg_temp.normalize_fa(symbol)
 WHERE symbol IS DISTINCT FROM pg_temp.normalize_fa(symbol);

-- 3. Snapshots. If a contract has a row under both spellings on one day, keep
--    the one with more data: a live snapshot has bid, ask and open interest, a
--    backfilled row does not.
DELETE FROM quote_snapshots s
 USING (
    SELECT ctid AS row_id,
           row_number() OVER (
               PARTITION BY trade_date, pg_temp.normalize_fa(contract_symbol)
               ORDER BY (bid_price > 0)::int + (ask_price > 0)::int + (open_interest > 0)::int DESC,
                        (underlying_price IS NOT NULL) DESC,
                        captured_at DESC,
                        contract_symbol DESC
           ) AS n
    FROM quote_snapshots
 ) ranked
 WHERE s.ctid = ranked.row_id AND ranked.n > 1;

UPDATE quote_snapshots
   SET contract_symbol   = pg_temp.normalize_fa(contract_symbol),
       underlying_symbol = pg_temp.normalize_fa(underlying_symbol)
 WHERE contract_symbol   IS DISTINCT FROM pg_temp.normalize_fa(contract_symbol)
    OR underlying_symbol IS DISTINCT FROM pg_temp.normalize_fa(underlying_symbol);

-- 4. Symbols inside the backtest runs' JSON (params.underlying is filtered on by
--    GET /backtests). The mapped characters cannot change JSON structure.
UPDATE backtest_runs
   SET params  = pg_temp.normalize_fa(params::text)::jsonb,
       trades  = pg_temp.normalize_fa(trades::text)::jsonb,
       skipped = pg_temp.normalize_fa(skipped::text)::jsonb
 WHERE params::text  IS DISTINCT FROM pg_temp.normalize_fa(params::text)
    OR trades::text  IS DISTINCT FROM pg_temp.normalize_fa(trades::text)
    OR skipped::text IS DISTINCT FROM pg_temp.normalize_fa(skipped::text);

COMMIT;
