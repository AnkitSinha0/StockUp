// Package xbrl reads one XBRL instance document: the machine-readable copy of a company's
// results that it files with NSE. It turns the document into a flat list of facts, each with
// the dates it is about, and knows nothing about finance (which element means "sales" is the
// caller's business).
//
// A fact in XBRL is a value plus a pointer to a "context". The context says which company,
// which period (a span of dates for flows like sales, or one day for levels like debt) and,
// optionally, which slice (a business segment, a row of a breakdown table). This package
// resolves those pointers, so every Fact carries its own dates.
//
// Two defects are common in NSE's files (moatscan's survey of 391 real files, 2026-10-06;
// see DECISIONS.md) and are repaired here, each repair recorded in Doc.Repairs:
//
//  1. A context's declared period contradicts the dates the same document states for it in
//     DateOfStartOfReportingPeriod / DateOfEndOfReportingPeriod (a "FourD" declared as
//     Jul–Sep but stated, and valued, as Apr–Sep). The stated dates win.
//  2. The main contexts are never defined, though facts point at them. A missing duration
//     context is rebuilt from its stated dates; a missing instant "<X>I" takes the end date
//     of "<X>D".
//
// A context ID is only a label: "FourD" is a quarter in one file and a year in another. Only
// dates are trusted.
//
// One bad fact doesn't sink a document: it is skipped and counted in Doc.Skipped with the
// reason. A document fails only if it isn't XBRL, isn't well-formed XML, has a context with
// impossible dates, or yields no usable fact at all.
package xbrl

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
)

const day = "2006-01-02"

// ErrNotXBRL means the bytes are not an XBRL instance at all (often an HTML block page).
var ErrNotXBRL = errors.New("not an XBRL instance")

// Fact is one reported value with its period resolved.
type Fact struct {
	Element string // local name, e.g. "RevenueFromOperations"
	// Start and End are set for a duration ("sales from Apr 1 to Jun 30"); Instant for a
	// point in time ("borrowings on Jun 30"). Dates are YYYY-MM-DD.
	Start, End, Instant string
	Dims                string   // "Axis=Member" pairs, sorted, joined by ";". "" = the company's headline figure
	Unit                string   // "INR", "shares", "pure", "INR/shares"; "" for a text fact
	Decimals            string   // e.g. "-5" (rounded to lakhs), "INF" (exact)
	Num                 *float64 // numeric facts
	Text                string   // text facts (names, dates, yes/no)
}

// Doc is a parsed document.
type Doc struct {
	Taxonomy     string // the main in-bse-fin / in-capmkt namespace, which dates the format
	EntityScheme string // "NSESymbol", "ScripCode" (BSE code), "Symbol", ...: how the company is named
	Entity       string // e.g. "TCS" or "532540"
	Facts        []Fact
	Repairs      []string // every context this package rebuilt or re-dated, and why
	Skipped      []string // facts left out, and why
}

// Headline returns the dimensionless facts named element.
func (d *Doc) Headline(element string) []Fact {
	var out []Fact
	for _, f := range d.Facts {
		if f.Element == element && f.Dims == "" {
			out = append(out, f)
		}
	}
	return out
}

// Text returns the first non-empty dimensionless text value of element, or "".
func (d *Doc) Text(element string) string {
	for _, f := range d.Headline(element) {
		if f.Text != "" {
			return f.Text
		}
	}
	return ""
}

type context struct {
	id                  string
	scheme, entity      string
	start, end, instant time.Time
	dims                string
	rebuilt             bool
}

func (c *context) duration() bool { return !c.end.IsZero() }

type rawFact struct {
	element, ctx, unit, decimals, text string
	isNil                              bool
}

// Parse reads an XBRL instance document.
func Parse(data []byte) (*Doc, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	doc := &Doc{}
	contexts := map[string]*context{}
	units := map[string]string{}
	var facts []rawFact
	depth := 0
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if depth == 0 {
				return nil, fmt.Errorf("%w: %v", ErrNotXBRL, err)
			}
			return nil, fmt.Errorf("xml: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if depth == 1 {
				if t.Name.Local != "xbrl" {
					return nil, fmt.Errorf("%w: the root element is <%s>", ErrNotXBRL, t.Name.Local)
				}
				for _, a := range t.Attr {
					v := a.Value
					if (strings.Contains(v, "/in-bse-fin") || strings.Contains(v, "/in-capmkt")) &&
						(doc.Taxonomy == "" || len(v) < len(doc.Taxonomy)) {
						doc.Taxonomy = v // sub-namespaces extend the main one, so the shortest is it
					}
				}
				continue
			}
			if depth != 2 {
				continue // contexts, units and facts are the root's children
			}
			switch t.Name.Local {
			case "context":
				var xc xmlContext
				if err := dec.DecodeElement(&xc, &t); err != nil {
					return nil, fmt.Errorf("context: %w", err)
				}
				depth--
				c, err := xc.resolve()
				if err != nil {
					return nil, err
				}
				if _, dup := contexts[c.id]; dup {
					return nil, fmt.Errorf("context %q is defined twice", c.id)
				}
				contexts[c.id] = c
			case "unit":
				var xu xmlUnit
				if err := dec.DecodeElement(&xu, &t); err != nil {
					return nil, fmt.Errorf("unit: %w", err)
				}
				depth--
				units[xu.ID] = xu.name()
			default:
				f := rawFact{element: t.Name.Local}
				for _, a := range t.Attr {
					switch a.Name.Local {
					case "contextRef":
						f.ctx = a.Value
					case "unitRef":
						f.unit = a.Value
					case "decimals":
						f.decimals = a.Value
					case "nil":
						f.isNil = a.Value == "true"
					}
				}
				if f.ctx == "" {
					continue // schemaRef, footnote links: not facts; the decoder skips their insides
				}
				var body struct {
					Text string `xml:",chardata"`
				}
				if err := dec.DecodeElement(&body, &t); err != nil {
					return nil, fmt.Errorf("fact %s: %w", f.element, err)
				}
				depth--
				f.text = strings.TrimSpace(body.Text)
				facts = append(facts, f)
			}
		case xml.EndElement:
			depth--
		}
	}
	if depth == 0 && doc.Taxonomy == "" && len(contexts) == 0 && len(facts) == 0 {
		return nil, fmt.Errorf("%w: empty document", ErrNotXBRL)
	}

	if err := doc.repair(contexts, facts); err != nil {
		return nil, err
	}
	if err := doc.entity(contexts, facts); err != nil {
		return nil, err
	}

	for _, f := range facts {
		if f.isNil {
			continue // "deliberately no value": not reported, which is not zero
		}
		c, ok := contexts[f.ctx]
		if !ok {
			doc.Skipped = append(doc.Skipped, fmt.Sprintf("%s: unknown context %q", f.element, f.ctx))
			continue
		}
		out := Fact{Element: f.element, Dims: c.dims, Decimals: f.decimals}
		if c.duration() {
			out.Start, out.End = c.start.Format(day), c.end.Format(day)
		} else {
			out.Instant = c.instant.Format(day)
		}
		if f.unit != "" {
			u, ok := units[f.unit]
			if !ok {
				doc.Skipped = append(doc.Skipped, fmt.Sprintf("%s (%s): unknown unit %q", f.element, f.ctx, f.unit))
				continue
			}
			v, err := strconv.ParseFloat(f.text, 64)
			if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
				doc.Skipped = append(doc.Skipped, fmt.Sprintf("%s (%s): %q is not a number", f.element, f.ctx, truncate(f.text, 40)))
				continue
			}
			out.Unit, out.Num = u, &v
		} else {
			out.Text = f.text
		}
		doc.Facts = append(doc.Facts, out)
	}
	if len(doc.Facts) == 0 {
		return nil, errors.New("no usable facts in the document")
	}
	return doc, nil
}

// repair applies the two fixes described in the package comment.
func (d *Doc) repair(contexts map[string]*context, facts []rawFact) error {
	type span struct{ start, end string }
	stated := map[string]*span{}
	for _, f := range facts {
		if f.element != "DateOfStartOfReportingPeriod" && f.element != "DateOfEndOfReportingPeriod" {
			continue
		}
		s := stated[f.ctx]
		if s == nil {
			s = &span{}
			stated[f.ctx] = s
		}
		if f.element == "DateOfStartOfReportingPeriod" {
			s.start = f.text
		} else {
			s.end = f.text
		}
	}
	ids := make([]string, 0, len(stated))
	for id := range stated {
		ids = append(ids, id)
	}
	sort.Strings(ids) // repairs are listed in a stable order
	for _, id := range ids {
		s := stated[id]
		if s.start == "" || s.end == "" {
			continue
		}
		start, err1 := time.Parse(day, s.start)
		end, err2 := time.Parse(day, s.end)
		if err1 != nil || err2 != nil || end.Before(start) {
			return fmt.Errorf("context %s: stated reporting period %q to %q is not a valid date range", id, s.start, s.end)
		}
		c, ok := contexts[id]
		switch {
		case !ok:
			contexts[id] = &context{id: id, start: start, end: end, rebuilt: true}
			d.Repairs = append(d.Repairs, fmt.Sprintf("%s: not defined; rebuilt from its stated period %s to %s", id, s.start, s.end))
		case c.duration() && c.dims == "" && (!c.start.Equal(start) || !c.end.Equal(end)):
			d.Repairs = append(d.Repairs, fmt.Sprintf("%s: declared %s to %s, but the document states %s to %s; using the stated period",
				id, c.start.Format(day), c.end.Format(day), s.start, s.end))
			c.start, c.end = start, end
		}
	}
	for _, f := range facts {
		id := f.ctx
		if _, ok := contexts[id]; ok || !strings.HasSuffix(id, "I") {
			continue
		}
		dur, ok := contexts[strings.TrimSuffix(id, "I")+"D"]
		if !ok || !dur.duration() || dur.dims != "" {
			continue // stays unknown; the fact is skipped and counted
		}
		contexts[id] = &context{id: id, instant: dur.end, rebuilt: true}
		d.Repairs = append(d.Repairs, fmt.Sprintf("%s: not defined; rebuilt as the instant %s (the end of %s)", id, dur.end.Format(day), dur.id))
	}
	return nil
}

// entity finds the company identifier. Every declared context must agree on it (checked in
// ID order so the answer never depends on map order). A document whose contexts were all
// rebuilt falls back to its Symbol fact.
func (d *Doc) entity(contexts map[string]*context, facts []rawFact) error {
	ids := make([]string, 0, len(contexts))
	for id := range contexts {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		c := contexts[id]
		if c.rebuilt || c.entity == "" {
			continue
		}
		if d.Entity == "" {
			d.EntityScheme, d.Entity = c.scheme, c.entity
		} else if c.entity != d.Entity || c.scheme != d.EntityScheme {
			return fmt.Errorf("contexts name different companies: %s %q and %s %q", d.EntityScheme, d.Entity, c.scheme, c.entity)
		}
	}
	if d.Entity == "" {
		for _, f := range facts {
			if f.element == "Symbol" && f.text != "" {
				d.EntityScheme, d.Entity = "Symbol", f.text
				break
			}
		}
	}
	return nil
}

type xmlContext struct {
	ID     string `xml:"id,attr"`
	Entity struct {
		Identifier struct {
			Scheme string `xml:"scheme,attr"`
			Value  string `xml:",chardata"`
		} `xml:"identifier"`
		Segment xmlMembers `xml:"segment"`
	} `xml:"entity"`
	Period struct {
		Start   string `xml:"startDate"`
		End     string `xml:"endDate"`
		Instant string `xml:"instant"`
	} `xml:"period"`
	Scenario xmlMembers `xml:"scenario"`
}

type xmlMembers struct {
	Explicit []struct {
		Dim string `xml:"dimension,attr"`
		Val string `xml:",chardata"`
	} `xml:"explicitMember"`
	Typed []struct {
		Dim   string `xml:"dimension,attr"`
		Inner string `xml:",innerxml"`
	} `xml:"typedMember"`
}

func (xc xmlContext) resolve() (*context, error) {
	c := &context{id: xc.ID,
		entity: strings.TrimSpace(xc.Entity.Identifier.Value),
		scheme: path.Base(strings.TrimSpace(xc.Entity.Identifier.Scheme))}
	if c.scheme == "." {
		c.scheme = ""
	}
	parse := func(s, what string) (time.Time, error) {
		t, err := time.Parse(day, strings.TrimSpace(s))
		if err != nil {
			return time.Time{}, fmt.Errorf("context %s: bad %s %q", xc.ID, what, s)
		}
		return t, nil
	}
	var err error
	p := xc.Period
	switch {
	case strings.TrimSpace(p.Instant) != "":
		if c.instant, err = parse(p.Instant, "instant"); err != nil {
			return nil, err
		}
	case strings.TrimSpace(p.Start) != "" && strings.TrimSpace(p.End) != "":
		if c.start, err = parse(p.Start, "startDate"); err != nil {
			return nil, err
		}
		if c.end, err = parse(p.End, "endDate"); err != nil {
			return nil, err
		}
		if c.end.Before(c.start) {
			return nil, fmt.Errorf("context %s: ends before it starts", xc.ID)
		}
	default:
		return nil, fmt.Errorf("context %s: no instant and no start/end dates", xc.ID)
	}
	var dims []string
	for _, m := range append(xc.Scenario.Explicit, xc.Entity.Segment.Explicit...) {
		dims = append(dims, local(m.Dim)+"="+local(strings.TrimSpace(m.Val)))
	}
	for _, m := range append(xc.Scenario.Typed, xc.Entity.Segment.Typed...) {
		dims = append(dims, local(m.Dim)+"="+strings.Join(strings.Fields(stripTags(m.Inner)), " "))
	}
	sort.Strings(dims)
	c.dims = strings.Join(dims, ";")
	return c, nil
}

type xmlUnit struct {
	ID       string   `xml:"id,attr"`
	Measures []string `xml:"measure"`
	Divide   *struct {
		Num []string `xml:"unitNumerator>measure"`
		Den []string `xml:"unitDenominator>measure"`
	} `xml:"divide"`
}

func (u xmlUnit) name() string {
	join := func(ms []string) string {
		out := make([]string, len(ms))
		for i, m := range ms {
			out[i] = local(strings.TrimSpace(m))
		}
		return strings.Join(out, "*")
	}
	if u.Divide != nil {
		return join(u.Divide.Num) + "/" + join(u.Divide.Den)
	}
	return join(u.Measures)
}

// local drops a namespace prefix: "iso4217:INR" → "INR".
func local(s string) string {
	if i := strings.LastIndex(s, ":"); i >= 0 {
		return s[i+1:]
	}
	return s
}

func stripTags(s string) string {
	var b strings.Builder
	in := false
	for _, r := range s {
		switch {
		case r == '<':
			in = true
		case r == '>':
			in = false
		case !in:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
