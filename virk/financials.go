package virk

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

const financialsBase = "http://distribution.virk.dk/offentliggoerelser/_search"

// Financials holds the key figures extracted from the XBRL instance of a VIRK annual report.
//
// Two kinds of filing carry no figures. PDFOnly means only a PDF was filed; PDFs then lists
// every PDF annual-report filing for this CVR (newest first). Unreadable means the report has
// structured data, but none of the key figures could be read from it. In both cases Warning
// says so in plain text and DocumentURL points to the report itself, so that a caller never
// mistakes an older year for the newest one.
type Financials struct {
	CVR           string      `json:"cvr"`
	FiscalYearEnd string      `json:"fiscalYearEnd,omitempty"`
	PDFOnly       bool        `json:"pdfOnly,omitempty"`
	Unreadable    bool        `json:"unreadable,omitempty"`
	Warning       string      `json:"warning,omitempty"`
	DocumentURL   string      `json:"documentUrl,omitempty"`
	Currency      string      `json:"currency,omitempty"`
	Revenue       *int64      `json:"revenue,omitempty"`
	GrossProfit   *int64      `json:"grossProfit,omitempty"`
	Profit        *int64      `json:"profit,omitempty"`
	Equity        *int64      `json:"equity,omitempty"`
	Assets        *int64      `json:"assets,omitempty"`
	PDFs          []PDFFiling `json:"pdfs,omitempty"`
}

// figureCount returns how many of the key figures were found.
func (f *Financials) figureCount() int {
	n := 0
	for _, v := range []*int64{f.Revenue, f.GrossProfit, f.Profit, f.Equity, f.Assets} {
		if v != nil {
			n++
		}
	}
	return n
}

// PDFFiling is the locator for the readable document (normally a PDF) of one AARSRAPPORT.
type PDFFiling struct {
	FiscalYearEnd string `json:"fiscalYearEnd,omitempty"`
	Published     string `json:"published,omitempty"`
	URL           string `json:"url"`
}

// fsaFields maps field names to their XBRL tag local names (FSA namespace preferred, IFRS fallback).
var fsaFields = map[string][]string{
	"revenue":      {"Revenue"},
	"gross_profit": {"GrossProfitLoss", "GrossProfit"},
	"profit":       {"ProfitLoss"},
	"equity":       {"Equity"},
	"assets":       {"Assets"},
}

const (
	fsaNS = "http://xbrl.dcca.dk/fsa"
	// ifrsNS stands for every edition of the IFRS taxonomy; see canonicalNS.
	ifrsNS   = "ifrs-full"
	xbrliNS  = "http://www.xbrl.org/2003/instance"
	xbrldiNS = "http://xbrl.org/2006/xbrldi"
)

func (c *Client) Financials(cvr string) (*Financials, error) {
	return c.financialsForYear(cvr, 0)
}

// FinancialsByYear returns figures from the most recent AARSRAPPORT whose
// fiscal-year-end calendar year equals `year`.
func (c *Client) FinancialsByYear(cvr string, year int) (*Financials, error) {
	return c.financialsForYear(cvr, year)
}

// FinancialsAll returns figures from every AARSRAPPORT filing, newest first.
// Filings without figures are included with PDFOnly or Unreadable set and nil numeric fields.
// If the newest filing is one of those, its Warning also names the latest year that has figures.
func (c *Client) FinancialsAll(cvr string) ([]*Financials, error) {
	filings, err := c.fetchAnnualReports(cvr)
	if err != nil {
		return nil, err
	}
	var out []*Financials
	var firstErr error
	failed := 0
	for _, f := range filings {
		fin, _, err := c.financialsFromFiling(cvr, f)
		if err != nil {
			// One bad document must not hide the other years.
			failed++
			if firstErr == nil {
				firstErr = err
			}
			fin = &Financials{
				CVR:           cvr,
				FiscalYearEnd: filingFiscalYearEnd(f),
				Unreadable:    true,
				Warning:       err.Error(),
				DocumentURL:   documentURL(f),
			}
		}
		out = append(out, fin)
	}
	if failed > 0 && failed == len(out) {
		return nil, firstErr
	}
	noteLatestFigures(out)
	return out, nil
}

// noteLatestFigures extends the newest filing's warning, when it has no figures, with
// the year of the most recent figures in the list.
func noteLatestFigures(list []*Financials) {
	if len(list) == 0 || list[0].figureCount() > 0 {
		return
	}
	for _, f := range list[1:] {
		if f.figureCount() > 0 && f.FiscalYearEnd < list[0].FiscalYearEnd {
			list[0].Warning += fmt.Sprintf("; the most recent figures are for the fiscal year ending %s", f.FiscalYearEnd)
			return
		}
	}
}

func (c *Client) financialsForYear(cvr string, year int) (*Financials, error) {
	filings, err := c.fetchAnnualReports(cvr)
	if err != nil {
		return nil, err
	}
	filing, err := pickFromFilings(cvr, filings, year)
	if err != nil {
		return nil, err
	}
	fin, _, err := c.financialsFromFiling(cvr, filing)
	if err != nil {
		return nil, err
	}
	if fin.PDFOnly {
		fin.PDFs = collectPDFs(filings)
	}
	return fin, nil
}

func collectPDFs(filings []map[string]any) []PDFFiling {
	var out []PDFFiling
	for _, f := range filings {
		url := pdfURL(f)
		if url == "" {
			continue
		}
		published, _ := f["offentliggoerelsesTidspunkt"].(string)
		out = append(out, PDFFiling{
			FiscalYearEnd: filingFiscalYearEnd(f),
			Published:     published,
			URL:           url,
		})
	}
	return out
}

// FinancialsRaw returns the raw filing metadata JSON and XBRL document bytes for
// a CVR's AARSRAPPORT. `year == 0` picks the most recent filing; otherwise picks
// the most recent filing whose fiscal-year-end falls in that calendar year.
func (c *Client) FinancialsRaw(cvr string, year int) (filingJSON, xbrlDoc []byte, err error) {
	filing, err := c.pickFiling(cvr, year)
	if err != nil {
		return nil, nil, err
	}
	filingJSON, err = json.MarshalIndent(filing, "", "  ")
	if err != nil {
		return nil, nil, err
	}
	_, xbrlDoc, err = c.financialsFromFiling(cvr, filing)
	return filingJSON, xbrlDoc, err
}

// FinancialsRawAll returns a JSON array of all AARSRAPPORT filing metadata for a CVR, newest first.
func (c *Client) FinancialsRawAll(cvr string) ([]byte, error) {
	filings, err := c.fetchAnnualReports(cvr)
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(filings, "", "  ")
}

func (c *Client) pickFiling(cvr string, year int) (map[string]any, error) {
	filings, err := c.fetchAnnualReports(cvr)
	if err != nil {
		return nil, err
	}
	return pickFromFilings(cvr, filings, year)
}

func pickFromFilings(cvr string, filings []map[string]any, year int) (map[string]any, error) {
	if len(filings) == 0 {
		return nil, fmt.Errorf("no annual report found for CVR %s", cvr)
	}
	if year == 0 {
		return filings[0], nil
	}
	yearStr := strconv.Itoa(year)
	for _, f := range filings {
		if strings.HasPrefix(filingFiscalYearEnd(f), yearStr) {
			return f, nil
		}
	}
	return nil, fmt.Errorf("no AARSRAPPORT found for CVR %s with fiscal year ending in %d", cvr, year)
}

func filingFiscalYearEnd(filing map[string]any) string {
	regnskab, ok := filing["regnskab"].(map[string]any)
	if !ok {
		return ""
	}
	period, ok := regnskab["regnskabsperiode"].(map[string]any)
	if !ok {
		return ""
	}
	end, _ := period["slutDato"].(string)
	return end
}

// financialsFromFiling extracts the figures of one filing, and returns the XBRL document
// they came from. It errors only if no document could be fetched and parsed.
func (c *Client) financialsFromFiling(cvr string, filing map[string]any) (*Financials, []byte, error) {
	fiscalYearEnd := filingFiscalYearEnd(filing)
	label := "the annual report"
	if fiscalYearEnd != "" {
		label = "the annual report for the fiscal year ending " + fiscalYearEnd
	}

	var best *Financials
	var bestDoc []byte
	var firstErr error
	for _, docURL := range xbrlURLs(filing) {
		content, err := c.download(docURL)
		var fin *Financials
		if err == nil {
			fin, err = parseXBRL(content, fiscalYearEnd)
		}
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if best == nil || fin.figureCount() > best.figureCount() {
			best, bestDoc = fin, content
		}
		// Profit, equity and assets are mandatory, so a document without them is
		// incomplete and the next one may hold the actual statements.
		if fin.Profit != nil && fin.Equity != nil && fin.Assets != nil {
			break
		}
	}

	if best == nil {
		if firstErr != nil {
			return nil, nil, fmt.Errorf("%s exists but could not be read: %w", label, firstErr)
		}
		best = &Financials{}
	}
	best.CVR = cvr
	best.FiscalYearEnd = fiscalYearEnd
	if best.figureCount() > 0 {
		return best, bestDoc, nil
	}

	best.DocumentURL = documentURL(filing)
	if bestDoc == nil && firstErr == nil && !hasInlineXBRL(filing) {
		best.PDFOnly = true
		best.Warning = label + " exists only as a PDF, so its figures could not be extracted"
		return best, nil, nil
	}
	best.Unreadable = true
	best.Warning = label + " exists, but none of its key figures could be read"
	if firstErr != nil {
		best.Warning += fmt.Sprintf(" (%v)", firstErr)
	}
	return best, bestDoc, nil
}

// FinancialsDocuments returns the readable document of every AARSRAPPORT for a CVR, newest
// first: the PDF, or the XHTML report when no PDF was filed.
// `year != 0` filters to the filing whose fiscal-year end falls in that calendar year.
func (c *Client) FinancialsDocuments(cvr string, year int) ([]PDFFiling, error) {
	filings, err := c.fetchAnnualReports(cvr)
	if err != nil {
		return nil, err
	}
	yearStr := ""
	if year != 0 {
		yearStr = strconv.Itoa(year)
	}
	var out []PDFFiling
	for _, f := range filings {
		url := documentURL(f)
		if url == "" {
			continue
		}
		end := filingFiscalYearEnd(f)
		if yearStr != "" && !strings.HasPrefix(end, yearStr) {
			continue
		}
		published, _ := f["offentliggoerelsesTidspunkt"].(string)
		out = append(out, PDFFiling{
			FiscalYearEnd: end,
			Published:     published,
			URL:           url,
		})
	}
	return out, nil
}

// fetchAnnualReports returns every AARSRAPPORT filing for a CVR, sorted newest-first
// by fiscal year, then by publication time.
// size=100 is generous — no real Danish company has published more than that.
func (c *Client) fetchAnnualReports(cvr string) ([]map[string]any, error) {
	cvrInt, err := strconv.Atoi(cvr)
	if err != nil {
		return nil, fmt.Errorf("invalid CVR number: %s", cvr)
	}

	query := map[string]any{
		"query": map[string]any{
			"bool": map[string]any{
				"must": []any{
					map[string]any{"term": map[string]any{"cvrNummer": cvrInt}},
					map[string]any{"match": map[string]any{"dokumenter.dokumentType": "AARSRAPPORT"}},
				},
			},
		},
		"sort": []any{map[string]any{"offentliggoerelsesTidspunkt": map[string]any{"order": "desc"}}},
		"size": 100,
	}

	raw, err := c.postJSON(financialsBase, query)
	if err != nil {
		return nil, err
	}

	var result struct {
		Hits struct {
			Hits []struct {
				Source map[string]any `json:"_source"`
			} `json:"hits"`
		} `json:"hits"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(result.Hits.Hits))
	for _, h := range result.Hits.Hits {
		out = append(out, h.Source)
	}
	sortFilings(out)
	return out, nil
}

// sortFilings orders filings by fiscal-year end, newest first, keeping the incoming
// (publication) order within a year. Without this, a late correction of an old report
// would pass for the newest one.
func sortFilings(filings []map[string]any) {
	key := func(f map[string]any) string {
		if end := filingFiscalYearEnd(f); end != "" {
			return end
		}
		published, _ := f["offentliggoerelsesTidspunkt"].(string)
		return published
	}
	sort.SliceStable(filings, func(i, j int) bool { return key(filings[i]) > key(filings[j]) })
}

func (c *Client) download(url string) ([]byte, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(c.username, c.password)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download returned HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

type filingDoc struct {
	kind, mime, url string
}

func filingDocs(filing map[string]any) []filingDoc {
	docs, _ := filing["dokumenter"].([]any)
	var out []filingDoc
	for _, d := range docs {
		doc, ok := d.(map[string]any)
		if !ok {
			continue
		}
		kind, _ := doc["dokumentType"].(string)
		mime, _ := doc["dokumentMimeType"].(string)
		url, _ := doc["dokumentUrl"].(string)
		if url != "" {
			out = append(out, filingDoc{kind, strings.ToLower(mime), url})
		}
	}
	return out
}

func (d filingDoc) isHTML() bool { return strings.Contains(d.mime, "html") }
func (d filingDoc) isXML() bool  { return strings.Contains(d.mime, "xml") && !d.isHTML() }
func (d filingDoc) isPDF() bool  { return strings.Contains(d.mime, "pdf") }

// xbrlURLs returns the XBRL instance documents of a filing in the order to try them.
//
// A filing often holds the report twice, in no fixed order: as XHTML with inline XBRL for
// people, and as a plain XBRL instance with the same facts. Only the latter is parsed here.
// Listed companies put their IFRS statements in a separate AARSRAPPORT_ESEF instance.
// Other document types (such as a parent company's group accounts) are not this company's.
func xbrlURLs(filing map[string]any) []string {
	var out []string
	for _, kind := range []string{"AARSRAPPORT", "AARSRAPPORT_ESEF"} {
		for _, d := range filingDocs(filing) {
			if d.kind == kind && d.isXML() {
				out = append(out, d.url)
			}
		}
	}
	return out
}

func hasInlineXBRL(filing map[string]any) bool {
	for _, d := range filingDocs(filing) {
		if d.kind == "AARSRAPPORT" && d.isHTML() {
			return true
		}
	}
	return false
}

func pdfURL(filing map[string]any) string {
	for _, d := range filingDocs(filing) {
		if d.kind == "AARSRAPPORT" && d.isPDF() {
			return d.url
		}
	}
	return ""
}

// documentURL returns the report a person can read: the PDF, or else the XHTML version,
// which newer filings have instead.
func documentURL(filing map[string]any) string {
	if url := pdfURL(filing); url != "" {
		return url
	}
	for _, d := range filingDocs(filing) {
		if d.kind == "AARSRAPPORT" && d.isHTML() {
			return d.url
		}
	}
	return ""
}

// xbrlContext describes an xbrli:context element: the period it reports on,
// and whether it carries scenario dimensions (explicitMember / typedMember).
// Dimensioned contexts describe sub-breakdowns (e.g. equity per equity-component)
// rather than the consolidated figure, so we skip them when extracting top-line numbers.
type xbrlContext struct {
	periodStart  string // empty for instants
	periodEnd    string
	hasDimension bool
}

type xbrlFact struct {
	namespace  string
	localName  string
	contextRef string
	unitRef    string
	nilFlag    bool
	value      string
}

// parseXBRL extracts key financial figures from an XBRL instance document.
// Inline XBRL (XHTML) is not supported: its facts are ix:nonFraction elements.
// fiscalYearEnd (YYYY-MM-DD) is used to pick the current-period context; pass ""
// to accept any period (first match wins).
func parseXBRL(content []byte, fiscalYearEnd string) (*Financials, error) {
	dec := xml.NewDecoder(bytes.NewReader(content))
	dec.Strict = false

	contexts := map[string]xbrlContext{}
	units := map[string]string{}
	var facts []xbrlFact

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("XBRL parse error: %w", err)
		}
		start, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}

		if start.Name.Space == xbrliNS && start.Name.Local == "context" {
			id := findAttr(start, "", "id")
			ctx, err := readContext(dec)
			if err != nil {
				return nil, err
			}
			if id != "" {
				contexts[id] = ctx
			}
			continue
		}

		if start.Name.Space == xbrliNS && start.Name.Local == "unit" {
			var unit struct {
				Measure string `xml:"measure"`
			}
			id := findAttr(start, "", "id")
			if err := dec.DecodeElement(&unit, &start); err != nil {
				return nil, fmt.Errorf("read unit %s: %w", id, err)
			}
			units[id] = strings.TrimSpace(unit.Measure)
			continue
		}

		if ns := canonicalNS(start.Name.Space); ns == fsaNS || ns == ifrsNS {
			ctxRef := findAttr(start, "", "contextRef")
			nilAttr := findAttr(start, "http://www.w3.org/2001/XMLSchema-instance", "nil")
			var text string
			if err := dec.DecodeElement(&text, &start); err != nil {
				return nil, fmt.Errorf("read fact %s: %w", start.Name.Local, err)
			}
			facts = append(facts, xbrlFact{
				namespace:  ns,
				localName:  start.Name.Local,
				contextRef: ctxRef,
				unitRef:    findAttr(start, "", "unitRef"),
				nilFlag:    nilAttr == "true",
				value:      strings.TrimSpace(text),
			})
		}
	}

	values := map[string]*int64{}
	currency := ""
	for field, locals := range fsaFields {
		for _, local := range locals {
			for _, ns := range []string{fsaNS, ifrsNS} {
				if v, unitRef := pickValue(facts, contexts, ns, local, fiscalYearEnd); v != nil {
					values[field] = v
					if code, ok := strings.CutPrefix(units[unitRef], "iso4217:"); ok {
						currency = code
					}
					break
				}
			}
			if values[field] != nil {
				break
			}
		}
	}

	return &Financials{
		Currency:    currency,
		Revenue:     values["revenue"],
		GrossProfit: values["gross_profit"],
		Profit:      values["profit"],
		Equity:      values["equity"],
		Assets:      values["assets"],
	}, nil
}

// canonicalNS maps every edition of the IFRS taxonomy, whose namespace carries its release
// date, to ifrsNS. Other namespaces are returned unchanged.
func canonicalNS(ns string) string {
	if strings.Contains(ns, "://xbrl.ifrs.org/taxonomy/") && strings.HasSuffix(ns, "/ifrs-full") {
		return ifrsNS
	}
	return ns
}

// pickValue returns the fact for the fiscal year and its unit. When several periods end on
// the same date, such as the full year and its last quarter, the longest wins.
func pickValue(facts []xbrlFact, contexts map[string]xbrlContext, ns, local, fiscalYearEnd string) (*int64, string) {
	var best *int64
	var bestUnit string
	bestDays := -1
	for _, f := range facts {
		if f.nilFlag || f.namespace != ns || f.localName != local {
			continue
		}
		ctx, ok := contexts[f.contextRef]
		if !ok || ctx.hasDimension {
			continue
		}
		if fiscalYearEnd != "" && ctx.periodEnd != fiscalYearEnd {
			continue
		}
		v := strings.ReplaceAll(f.value, ",", ".")
		n, err := strconv.ParseFloat(v, 64)
		if err != nil {
			continue
		}
		days := ctx.days()
		if fiscalYearEnd == "" && best != nil {
			continue
		}
		if days > bestDays {
			iv := int64(n)
			best, bestUnit, bestDays = &iv, f.unitRef, days
		}
	}
	return best, bestUnit
}

// days returns the length of the context's period, or 0 for instants and unparsable dates.
func (c xbrlContext) days() int {
	start, err := time.Parse(time.DateOnly, c.periodStart)
	if err != nil {
		return 0
	}
	end, err := time.Parse(time.DateOnly, c.periodEnd)
	if err != nil || end.Before(start) {
		return 0
	}
	return int(end.Sub(start).Hours() / 24)
}

func readContext(dec *xml.Decoder) (xbrlContext, error) {
	var ctx xbrlContext
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return ctx, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if t.Name.Space == xbrldiNS && (t.Name.Local == "explicitMember" || t.Name.Local == "typedMember") {
				ctx.hasDimension = true
			}
			if t.Name.Space == xbrliNS && (t.Name.Local == "startDate" || t.Name.Local == "endDate" || t.Name.Local == "instant") {
				var text string
				if err := dec.DecodeElement(&text, &t); err != nil {
					return ctx, err
				}
				if t.Name.Local == "startDate" {
					ctx.periodStart = strings.TrimSpace(text)
				} else {
					ctx.periodEnd = strings.TrimSpace(text)
				}
				depth--
			}
		case xml.EndElement:
			depth--
		}
	}
	return ctx, nil
}

func findAttr(e xml.StartElement, space, local string) string {
	for _, a := range e.Attr {
		if a.Name.Local == local && (space == "" || a.Name.Space == space) {
			return a.Value
		}
	}
	return ""
}
