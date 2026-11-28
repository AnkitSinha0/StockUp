package reflist

import (
	"context"
	"database/sql"
	"fmt"
)

// Source is the raw-store name for the lists; each list's key is its file name.
const Source = "nse_lists"

// Imported says what one import did.
type Imported struct {
	Name       Name
	Rows       int // rows stored
	Duplicates int // rows repeating an earlier row's key (kept once)
	Bad        []Bad
}

// Import replaces the table for list n with the rows of body (saved as rawFileID), in
// one transaction.
func Import(ctx context.Context, db *sql.DB, n Name, rawFileID int64, body []byte) (res Imported, err error) {
	res.Name = n
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return res, err
	}
	defer func() {
		if err != nil {
			tx.Rollback()
		}
	}()
	insert := func(table, cols string, args ...any) error {
		q := fmt.Sprintf("INSERT INTO %s(%s, raw_file_id) VALUES (%s?) ON CONFLICT DO NOTHING", table, cols, placeholders(len(args)))
		r, err := tx.ExecContext(ctx, q, append(args, rawFileID)...)
		if err != nil {
			return err
		}
		if k, _ := r.RowsAffected(); k == 0 {
			res.Duplicates++
		} else {
			res.Rows++
		}
		return nil
	}
	clear := func(table string) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM "+table)
		return err
	}

	switch n {
	case SymbolChanges:
		rows, bad, perr := ParseSymbolChanges(body)
		if err = perr; err != nil {
			return res, err
		}
		res.Bad = bad
		if err = clear("symbol_changes"); err != nil {
			return res, err
		}
		for _, r := range rows {
			if err = insert("symbol_changes", "old_symbol, new_symbol, effective_date, company", r.Old, r.New, r.Effective.String(), r.Company); err != nil {
				return res, err
			}
		}
	case NameChanges:
		rows, bad, perr := ParseNameChanges(body)
		if err = perr; err != nil {
			return res, err
		}
		res.Bad = bad
		if err = clear("name_changes"); err != nil {
			return res, err
		}
		for _, r := range rows {
			if err = insert("name_changes", "symbol, old_name, new_name, effective_date", r.Symbol, r.OldName, r.NewName, r.Effective.String()); err != nil {
				return res, err
			}
		}
	case Delisted:
		rows, bad, perr := ParseDelisted(body)
		if err = perr; err != nil {
			return res, err
		}
		res.Bad = bad
		if err = clear("delistings"); err != nil {
			return res, err
		}
		for _, r := range rows {
			if err = insert("delistings", "symbol, company, delisted_date, kind, kind_text", r.Symbol, r.Company, r.Date.String(), r.Kind, r.KindText); err != nil {
				return res, err
			}
		}
	case Listed:
		rows, bad, perr := ParseListed(body)
		if err = perr; err != nil {
			return res, err
		}
		res.Bad = bad
		if err = clear("listed_equities"); err != nil {
			return res, err
		}
		for _, r := range rows {
			if err = insert("listed_equities", "symbol, company, series, listing_date, isin, face_value_paise, paid_up_paise, market_lot",
				r.Symbol, r.Company, r.Series, r.ListedOn.String(), r.ISIN, int64(r.FaceValue), int64(r.PaidUp), r.MarketLot); err != nil {
				return res, err
			}
		}
	default:
		return res, fmt.Errorf("unknown list %q", n)
	}
	return res, tx.Commit()
}

func placeholders(n int) string {
	s := ""
	for i := 0; i < n; i++ {
		s += "?, "
	}
	return s
}
