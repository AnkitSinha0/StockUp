package filingsync

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/AnkitSinha0/stockup/internal/fetch"
	"github.com/AnkitSinha0/stockup/internal/raw"
	"github.com/AnkitSinha0/stockup/internal/xbrl"
)

// ParserVersion is stored with every parse. Bump it whenever the parser or the choice of
// stored facts would produce different rows from the same file; Ingest then re-parses.
const ParserVersion = 1

type pendingDoc struct{ name, url string }

// pending lists XBRL files not tried yet, in download order: the preferred view of each
// company and period first (consolidated if the company files one for that period, else
// standalone), then the rest; newest period first within each group.
func (s *Syncer) pending(ctx context.Context) ([]pendingDoc, error) {
	only, args := "", []any{}
	if len(s.Symbols) > 0 {
		only = " AND r.symbol IN (" + strings.TrimSuffix(strings.Repeat("?,", len(s.Symbols)), ",") + ")"
		for _, sym := range s.Symbols {
			args = append(args, strings.ToUpper(sym))
		}
	}
	rows, err := s.DB.QueryContext(ctx, `
		WITH cand AS (
			SELECT r.xbrl_name, r.xbrl_url, r.period_to,
				CASE WHEN r.view = 'consolidated' OR NOT EXISTS (
					SELECT 1 FROM result_filings c
					WHERE c.symbol = r.symbol AND c.period_to = r.period_to AND c.view = 'consolidated' AND c.has_result = 1)
				THEN 0 ELSE 1 END AS prio
			FROM result_filings r
			WHERE r.has_result = 1 AND r.xbrl_name IS NOT NULL`+only+`
		)
		SELECT c.xbrl_name, MIN(c.xbrl_url), MIN(c.prio) AS p, MAX(c.period_to) AS t
		FROM cand c LEFT JOIN xbrl_docs d ON d.name = c.xbrl_name
		WHERE d.name IS NULL
		GROUP BY c.xbrl_name
		ORDER BY p, t DESC, c.xbrl_name`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []pendingDoc
	for rows.Next() {
		var d pendingDoc
		var p int
		var t string
		if err := rows.Scan(&d.name, &d.url, &p, &t); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// Docs downloads pending XBRL files and parses each as it arrives. limit caps requests.
func (s *Syncer) Docs(ctx context.Context, limit int, sum *Summary) error {
	todo, err := s.pending(ctx)
	if err != nil {
		return err
	}
	s.log("%d XBRL file(s) to download", len(todo))
	start := s.Client.Requests
	defer func() { sum.Requests += s.Client.Requests - start }()
	for i, d := range todo {
		if ctx.Err() != nil {
			sum.StoppedFor = "interrupted"
			return nil
		}
		if limit > 0 && s.Client.Requests-start >= limit {
			sum.StoppedFor = fmt.Sprintf("request limit of %d reached", limit)
			return nil
		}
		if !s.allowedLink(d.url) {
			s.log("%s: link %q is not on an allowed archive host; not requested", d.name, d.url)
			if err := s.markDoc(ctx, d, "bad_link", 0); err != nil {
				return err
			}
			sum.BadDoc++
			continue
		}
		if err := s.warm(ctx); err != nil {
			return s.stop(sum, err, d.name)
		}
		body, err := s.Client.Get(ctx, d.url)
		if errors.Is(err, fetch.ErrNotFound) {
			sum.DocsNotFound++
			if err := s.markDoc(ctx, d, "not_found", 0); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return s.stop(sum, err, d.name)
		}
		if looksLikeWebPage(body) {
			sum.StoppedFor = fmt.Sprintf("NSE sent a web page instead of %s (usually a block); nothing stored, try again later", d.name)
			return nil
		}
		if _, perr := xbrl.Parse(body); errors.Is(perr, xbrl.ErrNotXBRL) {
			s.log("%s: not an XBRL file (%v); not stored", d.name, perr)
			sum.BadDoc++
			if err := s.markDoc(ctx, d, "not_xbrl", 0); err != nil {
				return err
			}
			continue
		}
		f, err := s.Raw.Save(ctx, DocSource, d.name, d.url, ".xml", body)
		if err != nil {
			return err
		}
		if err := s.markDoc(ctx, d, "ok", f.ID); err != nil {
			return err
		}
		sum.Docs++
		if err := s.parse(ctx, f, d.name, body, sum); err != nil {
			return err
		}
		if (i+1)%500 == 0 {
			s.log("  %d of %d files (%d new, %d not found)", i+1, len(todo), sum.Docs, sum.DocsNotFound)
		}
	}
	return nil
}

// looksLikeWebPage catches block and error pages, which arrive with status 200.
func looksLikeWebPage(body []byte) bool {
	head := strings.ToLower(string(bytes.TrimSpace(body[:min(len(body), 512)])))
	return strings.HasPrefix(head, "<!doctype html") || strings.HasPrefix(head, "<html")
}

func (s *Syncer) markDoc(ctx context.Context, d pendingDoc, status string, rawID int64) error {
	var id any
	if rawID != 0 {
		id = rawID
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO xbrl_docs (name, url, status, raw_file_id, checked_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (name) DO UPDATE SET url = excluded.url, status = excluded.status,
			raw_file_id = excluded.raw_file_id, checked_at = excluded.checked_at`,
		d.name, d.url, status, id, s.now().Unix())
	return err
}

// parse stores what the parser makes of one raw file, replacing an older parser version's
// result. A file the parser rejects is recorded as failed with the reason.
func (s *Syncer) parse(ctx context.Context, f raw.File, name string, body []byte, sum *Summary) error {
	doc, perr := xbrl.Parse(body)
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			tx.Rollback()
			s.elements = nil // ids inserted in this transaction are gone
		}
	}()
	if _, err := tx.ExecContext(ctx, `DELETE FROM xbrl_parses WHERE raw_file_id = ?`, f.ID); err != nil {
		return err
	}
	now := s.now().Unix()
	if perr != nil {
		sum.ParseFailed++
		if _, err := tx.ExecContext(ctx, `INSERT INTO xbrl_parses (raw_file_id, doc_name, parser_version, status, error, facts, ingested_at)
			VALUES (?, ?, ?, 'failed', ?, 0, ?)`, f.ID, name, ParserVersion, perr.Error(), now); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		committed = true
		return nil
	}
	start, end := reportingPeriod(doc)
	var headline []xbrl.Fact
	for _, x := range doc.Facts {
		if x.Dims == "" && x.Num != nil {
			headline = append(headline, x)
		}
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO xbrl_parses (raw_file_id, doc_name, parser_version, status, taxonomy,
		entity_scheme, entity, view, period_start, period_end, facts, repairs, skipped, ingested_at)
		VALUES (?, ?, ?, 'ok', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		f.ID, name, ParserVersion, nullable(doc.Taxonomy), nullable(doc.EntityScheme), nullable(doc.Entity),
		nullable(docView(doc)), nullable(start), nullable(end), len(headline),
		nullable(strings.Join(doc.Repairs, "\n")), nullable(strings.Join(doc.Skipped, "\n")), now)
	if err != nil {
		return err
	}
	parseID, err := res.LastInsertId()
	if err != nil {
		return err
	}
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO xbrl_facts (parse_id, element_id, period_start, period_end, is_instant, unit, decimals, value)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, x := range headline {
		el, err := s.element(ctx, tx, x.Element)
		if err != nil {
			return err
		}
		var pStart any
		pEnd, instant := x.End, 0
		if x.Instant != "" {
			pEnd, instant = x.Instant, 1
		} else {
			pStart = x.Start
		}
		if _, err := stmt.ExecContext(ctx, parseID, el, pStart, pEnd, instant, x.Unit, nullable(x.Decimals), *x.Num); err != nil {
			return fmt.Errorf("%s %s: %w", name, x.Element, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	committed = true
	sum.Parsed++
	return nil
}

// element returns the id of an element name, inserting it if new. The cache lives on the
// Syncer and is dropped whenever a parse transaction doesn't commit (see parse), so it never
// holds an id that a rollback took away.
func (s *Syncer) element(ctx context.Context, tx *sql.Tx, name string) (int64, error) {
	if id, ok := s.elements[name]; ok {
		return id, nil
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO xbrl_elements (name) VALUES (?)`, name); err != nil {
		return 0, err
	}
	var id int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM xbrl_elements WHERE name = ?`, name).Scan(&id); err != nil {
		return 0, err
	}
	if s.elements == nil {
		s.elements = map[string]int64{}
	}
	s.elements[name] = id
	return id, nil
}

// reportingPeriod is the document's own main period: of the spans it states in
// DateOfStart/EndOfReportingPeriod, the latest end, and for that end the shortest span (the
// quarter, not the year to date).
func reportingPeriod(d *xbrl.Doc) (start, end string) {
	for _, x := range d.Headline("DateOfEndOfReportingPeriod") {
		if x.Start == "" {
			continue
		}
		if x.End > end || (x.End == end && x.Start > start) {
			start, end = x.Start, x.End
		}
	}
	return start, end
}

func docView(d *xbrl.Doc) string {
	v := strings.ToLower(d.Text("NatureOfReportStandaloneConsolidated"))
	switch {
	case strings.Contains(v, "consolidated") && !strings.Contains(v, "non"):
		return "consolidated"
	case v != "":
		return "standalone"
	}
	return ""
}
