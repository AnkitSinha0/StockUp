// Package corpact turns NSE's free-text corporate-action "purpose" into actions.
//
// The text is typed by hand and varies a lot (194 different shapes in 2010 alone):
//
//	BONUS 1:1/DIV-RS 29          AGM/DIV-RS.6.05/- PER SHARE     INTERIM DIVIDEND
//	FV SPLIT RS.10 TO RS.2       BON 1:1/FV SPL RS.10TORS.5      DIV-FIN RS.2+SPL RS.1
//	RIGHTS 1:4 @PREM RS.40/-     2ND INT DIV-RS.2/- PR SHR       SCHEME OF ARRANGEMENT
//
// The approach: drop the rupee suffix "/-", split the text into parts on "/", and
// classify each part by pattern. Rules that matter:
//
//   - "SPL" means *special* in "SPL DIV" and "+SPL RS.1", but *split* in
//     "FV SPL RS.10TORS.5". A part is a split only if it names two face values joined
//     by TO.
//   - A dividend whose amount isn't written ("INTERIM DIVIDEND") gets Amount nil:
//     unknown, never 0.
//   - "2ND INTERIM DIVIDEND": the 2 is an ordinal, not rupees.
//   - Meetings and book closures (AGM, EGM, ANNUAL BOOK CLOSURE) aren't actions.
//   - A part that fits no rule is returned as Unparsed, so it can be reviewed;
//     nothing is guessed.
//
// See Market/Lesson13 for what splits, bonuses and dividends do to prices.
package corpact

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/AnkitSinha0/stockup/internal/money"
)

// ParserVersion changes whenever Parse's output changes for some input.
// 2: "CONSOLIDATION-RS5 TO RS10" (with a hyphen) is understood.
// 3: splits without "RS", SPDV/SPLDV/INTDV dividends with "&" amounts, "BONUS ISSUE",
// bonuses in debt or preference shares as schemes, "CAP RED" as a scheme.
// 4: "SUB DIV FRM RS 10 TO RS 2" is a split (it was read as a dividend).
const ParserVersion = 4

// Kind of action.
type Kind string

const (
	Dividend      Kind = "dividend"      // cash per share; Amount nil if not stated
	Bonus         Kind = "bonus"         // New free shares for every Held
	Split         Kind = "split"         // face value FromFV → ToFV (smaller): more shares
	Consolidation Kind = "consolidation" // face value FromFV → ToFV (larger): fewer shares
	Rights        Kind = "rights"        // the right to buy New shares for every Held, at face value + Premium
	Scheme        Kind = "scheme"        // merger, demerger, arrangement, capital reduction: needs a human
)

// Action is one economic event in a purpose text.
type Action struct {
	Kind    Kind
	Amount  *money.Paise // Dividend
	New     int64        // Bonus, Rights
	Held    int64        // Bonus, Rights
	FromFV  money.Paise  // Split, Consolidation
	ToFV    money.Paise  // Split, Consolidation
	Premium *money.Paise // Rights; nil if not stated
	Part    string       // the text this came from
}

// Parsed is the result for one purpose text.
type Parsed struct {
	Actions  []Action
	Unparsed []string // parts no rule understood
}

var (
	num   = `(\d+(?:\.\d+)?)`
	rs    = `R[SE]\s*[.-]?\s*` // "RS.2", "RE 1", "RS-525"
	rsOpt = `(?:` + rs + `)?`
	from  = `(?:(?:FRM|FROM|FR)\s*-?\s*)?`
	// Face value split, e.g. "FV SPLIT RS.10 TO RS.2", "FV SPL-RS10TORE1", "FVSPLT FRM RS 10 TO RS 2",
	// "SPL RS10TORE1" (after an INT DIV part). The rupee sign is often left out on one
	// side or both ("FV SPLT FRM RS 10 TO 1", "FVSPLIT10TO2", "FV SPL 10 TO 2").
	// Typos seen in real files are accepted too: "FV-SPTLRS10TORS2", "STK SPT10 TO1", "FVS RS.5TORE.1".
	// "SUB DIV FRM RS 10 TO RS 2" (sub-division) is a split too, not a dividend.
	splitRe = regexp.MustCompile(`(?:FV\s*-?\s*SP(?:LIT|LT|TL|L|T)?|FVS|STK\s*SPT|SUB\s*-?\s*DIV\w*|SPLIT|SPLT|SPL)\s*-?\s*` + from + rsOpt + num + `\s*TO\s*` + rsOpt + num)
	// "CONSOLIDATION RE1 TO RS10", "CONSOLIDATION-RS5 TO RS10", "CNSLDATNRE1 TO RS10".
	consRe = regexp.MustCompile(`(?:CONSOLIDAT\w*|CNSLDATN)\s*-?\s*` + from + rsOpt + num + `\s*TO\s*` + rsOpt + num)
	// "BONS1:1" (a real typo) as well as BON / BONUS.
	// "BONUS @ 1:1", "BONUS: 1:4" and "BONUS ISSUE 1 : 1" too.
	bonusRe = regexp.MustCompile(`\bBON(?:US|S)?(?:\s*ISSUE)?[\s@:-]*(\d+)\s*:\s*(\d+)\b`)
	// A bonus in a different class of share or in debt: "BONUS 1 DVR : 10 EQ SHARE",
	// "BON DEB 1:1", "SCH AGMT-BONUS NCRPS 4:1" (preference shares). Not more ordinary
	// shares, so it's handled like a scheme.
	otherClassBonusRe = regexp.MustCompile(`\bBON(?:US)?\s*(?:\d+\s*[A-Z]+\s*:\s*\d+|DEB|NCRPS|PREF)`)
	rightsRe          = regexp.MustCompile(`\b(?:RIGHTS?|RHTS?|RH)[\s@-]*(?:EQ\s*)?(\d+)\s*:\s*(\d+)`)
	premRe            = regexp.MustCompile(`@\s*PRE?M\s*(?:` + rs + `)?` + num)
	atParRe           = regexp.MustCompile(`\bAT PAR\b`)
	// DIV anywhere ("2DINTDIV", "DIVRS.2.50"), DV in its short forms ("DV-FIN 7.5+SPL 7.5",
	// "SPDV - RS 10 & 15", "SPLDV RS 35", "INTDV", a bare "DV"), "DI-RS 5 PER SHARE".
	divRe = regexp.MustCompile(`DIV|DV\b|DV\s*-|DV\s*R[SE]|SPDV|SPLDV|INTDV|\bDI-R[SE]`)
	// A part that is only an amount after INT/FIN/SPL, split off a DIV part by "/":
	// "INT RS 5 PER SHARE", "INT-RS 0.40", "FIN RS 18+SPL RS 25", "SPL-2.50". (A split
	// such as "SPL RS10TORE1" is matched before this.)
	divAmountOnlyRe = regexp.MustCompile(`^(?:INT|FIN|SPL|SP)\b[\s.-]*` + rsOpt + `\d`)
	// "& 15" in "SPDV - RS 10 & 15": a second amount without its rupee sign.
	ampAmountRe = regexp.MustCompile(`&\s*` + num)
	// A part that is nothing but an amount: the second dividend amount when "/" also
	// separates the amounts ("AGM/DV/SPDV RS 3.75/1.25", "SPDV/DIVRS-525/160 PR SH").
	amountOnlyRe = regexp.MustCompile(`^` + rsOpt + num + `(?:\s*(?:PR|PER)\s*SH\w*)?$`)
	// "PER SHARE" and its abbreviations, left over after a split ("TO RS2PERSH").
	perShareRe = regexp.MustCompile(`(?:PR|PER)\s*SH\w*`)
	// Meetings and other notices without money: ignored when no other rule matched.
	meetingRe = regexp.MustCompile(`MEETING|\bAGM\b|\bEGM\b|ELE?CTI?O?N|ELCTN|DIRECTOR|\bDIRS?\b|BOOK CLOS|CLOSURE|POSTAL BALLOT|CANCEL`)
	amountRe  = regexp.MustCompile(rs + num)
	// A bare amount right after DIV- or FIN/INT/SPL: "DIV-1", "DIV-FIN 2+SPL 1". The
	// closing \b keeps ordinals out: in "2ND INT DIV" the 2 is followed by a letter.
	bareAmountRe = regexp.MustCompile(`(?:DIV|FIN|INT|SPL|SP)\s*[-.]?\s*` + num + `\b`)
	percentRe    = regexp.MustCompile(num + `\s*%`)
	schemeRe     = regexp.MustCompile(`SCHEME|SCHM|SCH OF|ARRANG|AMALGAM|DEMERG|MERGER|CAPITAL REDUCTION|REDUCTION OF CAPITAL|\bCAP\s*REDU?C?T?N?\b`)
	// Not economic: meetings, book closures, director elections, cancellations.
	ignoreRe = regexp.MustCompile(`^(?:AGM|EGM|ANNUAL GENERAL MEETINGS?|ANNUAL BOOK CLOSURE|ANNUAL CLOSURE|ANN BOOK CLSR|BOOK CLOSURE.*|ELECT\w*\s*-?\s*DIR\w*|EXTRA ORDINARY GENERAL MEETING|GENERAL MEETING|POSTAL BALLOT)$`)
)

// Parse reads one purpose text.
func Parse(purpose string) Parsed {
	var out Parsed
	s := strings.ToUpper(strings.Join(strings.Fields(purpose), " "))
	s = strings.ReplaceAll(s, "/-", "")
	for _, part := range strings.Split(s, "/") {
		part = strings.TrimSpace(part)
		if part == "" || ignoreRe.MatchString(part) {
			continue
		}
		if m := amountOnlyRe.FindStringSubmatch(part); m != nil && len(out.Actions) > 0 && out.Actions[len(out.Actions)-1].Kind == Dividend {
			if v, err := money.ParseRupees(m[1]); err == nil && v > 0 {
				out.Actions = append(out.Actions, Action{Kind: Dividend, Amount: &v, Part: part})
				continue
			}
		}
		acts, ok := parsePart(part)
		if !ok {
			out.Unparsed = append(out.Unparsed, part)
			continue
		}
		out.Actions = append(out.Actions, acts...)
	}
	// "AGM/DIV/SPDV - RS 10 & 15": the bare "DIV" is only the label for the amounts in
	// the next part. When some dividend part states an amount, amount-less dividend
	// parts are labels, not a second dividend of unknown size.
	known := false
	for _, a := range out.Actions {
		known = known || (a.Kind == Dividend && a.Amount != nil)
	}
	if known {
		kept := out.Actions[:0]
		for _, a := range out.Actions {
			if a.Kind != Dividend || a.Amount != nil {
				kept = append(kept, a)
			}
		}
		out.Actions = kept
	}
	return out
}

func parsePart(p string) ([]Action, bool) {
	var acts []Action
	if m := splitRe.FindStringSubmatch(p); m != nil {
		from, to, ok := faceValues(m[1], m[2])
		if !ok {
			return nil, false
		}
		k := Split
		if to > from {
			k = Consolidation
		}
		acts = append(acts, Action{Kind: k, FromFV: from, ToFV: to, Part: p})
		p = strings.Replace(p, m[0], " ", 1)
	}
	if m := consRe.FindStringSubmatch(p); m != nil {
		from, to, ok := faceValues(m[1], m[2])
		if !ok {
			return nil, false
		}
		acts = append(acts, Action{Kind: Consolidation, FromFV: from, ToFV: to, Part: p})
		p = strings.Replace(p, m[0], " ", 1)
	}
	if otherClassBonusRe.MatchString(p) && !bonusRe.MatchString(p) {
		return append(acts, Action{Kind: Scheme, Part: p}), true
	}
	if m := bonusRe.FindStringSubmatch(p); m != nil {
		n, h, ok := ratio(m[1], m[2])
		if !ok {
			return nil, false
		}
		acts = append(acts, Action{Kind: Bonus, New: n, Held: h, Part: p})
		p = strings.Replace(p, m[0], " ", 1)
	}
	if m := rightsRe.FindStringSubmatch(p); m != nil {
		n, h, ok := ratio(m[1], m[2])
		if !ok {
			return nil, false
		}
		a := Action{Kind: Rights, New: n, Held: h, Part: p}
		if pm := premRe.FindStringSubmatch(p); pm != nil {
			if v, err := money.ParseRupees(pm[1]); err == nil {
				a.Premium = &v
			}
		} else if atParRe.MatchString(p) {
			zero := money.Paise(0)
			a.Premium = &zero
		}
		// A rights issue of a different instrument (warrants, CCPS) is still a rights
		// issue for the equity holder; its value needs a human, but the ratio is kept.
		return append(acts, a), true
	}
	if schemeRe.MatchString(p) {
		return append(acts, Action{Kind: Scheme, Part: p}), true
	}
	if divRe.MatchString(p) || (len(acts) == 0 && divAmountOnlyRe.MatchString(p)) {
		a := Action{Kind: Dividend, Part: p}
		if amt, ok := dividendAmount(p); ok {
			a.Amount = &amt
		}
		return append(acts, a), true
	}
	if len(acts) > 0 && strings.TrimSpace(perShareRe.ReplaceAllString(p, "")) == "" {
		return acts, true
	}
	if len(acts) == 0 && meetingRe.MatchString(p) {
		return nil, true // a meeting or closure: nothing economic
	}
	// Something no rule knows (alone, or left over next to a split or bonus).
	return nil, false
}

// dividendAmount sums the rupee amounts in a dividend part ("DIV-FIN RS.2+SPL RS.1" is
// ₹3). A percentage ("DIVIDEND - 5%", preference shares) is of face value, which the
// text doesn't give, so it counts as not stated.
func dividendAmount(p string) (money.Paise, bool) {
	if percentRe.MatchString(p) {
		return 0, false
	}
	var total money.Paise
	found := false
	add := func(s string) bool {
		v, err := money.ParseRupees(s)
		if err != nil {
			return false
		}
		t, err := money.Add(total, v)
		if err != nil {
			return false
		}
		total, found = t, true
		return true
	}
	if ms := amountRe.FindAllStringSubmatch(p, -1); ms != nil {
		// "& 15" after "RS 10" is a second amount (regular plus special dividend).
		ms = append(ms, ampAmountRe.FindAllStringSubmatch(p, -1)...)
		for _, m := range ms {
			if !add(m[1]) {
				return 0, false
			}
		}
		return total, found
	}
	for _, m := range bareAmountRe.FindAllStringSubmatch(p, -1) {
		if !add(m[1]) {
			return 0, false
		}
	}
	return total, found
}

func faceValues(a, b string) (money.Paise, money.Paise, bool) {
	from, err1 := money.ParseRupees(a)
	to, err2 := money.ParseRupees(b)
	if err1 != nil || err2 != nil || from <= 0 || to <= 0 || from == to {
		return 0, 0, false
	}
	return from, to, true
}

func ratio(a, b string) (int64, int64, bool) {
	n, err1 := strconv.ParseInt(a, 10, 64)
	h, err2 := strconv.ParseInt(b, 10, 64)
	if err1 != nil || err2 != nil || n <= 0 || h <= 0 {
		return 0, 0, false
	}
	return n, h, true
}

// PriceFactor is what a pre-ex-date price must be multiplied by to be comparable with
// prices from the ex-date on, for actions that change the share count. ok is false for
// actions that don't (dividends) or that need more information (rights, schemes).
//
// A 1:1 bonus doubles the shares, so old prices are halved (factor 0.5). A split from
// ₹10 to ₹2 face value makes 5 shares of each, so the factor is 0.2.
func (a Action) PriceFactor() (float64, bool) {
	switch a.Kind {
	case Bonus:
		return float64(a.Held) / float64(a.Held+a.New), true
	case Split, Consolidation:
		return float64(a.ToFV) / float64(a.FromFV), true
	}
	return 0, false
}
