package virk

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseXBRL(t *testing.T) {
	xbrl := []byte(`<?xml version="1.0"?>
<xbrli:xbrl xmlns:xbrli="http://www.xbrl.org/2003/instance"
            xmlns:fsa="http://xbrl.dcca.dk/fsa"
            xmlns:xbrldi="http://xbrl.org/2006/xbrldi"
            xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">

  <xbrli:context id="ctx_current">
    <xbrli:entity><xbrli:identifier>1234</xbrli:identifier></xbrli:entity>
    <xbrli:period><xbrli:endDate>2024-12-31</xbrli:endDate></xbrli:period>
  </xbrli:context>

  <xbrli:context id="ctx_dim">
    <xbrli:entity><xbrli:identifier>1234</xbrli:identifier></xbrli:entity>
    <xbrli:period><xbrli:endDate>2024-12-31</xbrli:endDate></xbrli:period>
    <xbrli:scenario><xbrldi:explicitMember dimension="d:EquityDim">d:ShareCapital</xbrldi:explicitMember></xbrli:scenario>
  </xbrli:context>

  <xbrli:context id="ctx_old">
    <xbrli:entity><xbrli:identifier>1234</xbrli:identifier></xbrli:entity>
    <xbrli:period><xbrli:endDate>2023-12-31</xbrli:endDate></xbrli:period>
  </xbrli:context>

  <fsa:Revenue contextRef="ctx_current">1000000</fsa:Revenue>
  <fsa:GrossProfitLoss contextRef="ctx_current">500000</fsa:GrossProfitLoss>
  <fsa:ProfitLoss contextRef="ctx_current">200000</fsa:ProfitLoss>
  <fsa:Equity contextRef="ctx_current">3000000</fsa:Equity>
  <fsa:Equity contextRef="ctx_dim">1500000</fsa:Equity>
  <fsa:Assets contextRef="ctx_current">5000000</fsa:Assets>

  <!-- old period, should be ignored when fiscalYearEnd is specified -->
  <fsa:Revenue contextRef="ctx_old">900000</fsa:Revenue>

</xbrli:xbrl>`)

	fin, err := parseXBRL(xbrl, "2024-12-31")
	if err != nil {
		t.Fatalf("parseXBRL: %v", err)
	}
	assertInt64(t, "Revenue", fin.Revenue, 1000000)
	assertInt64(t, "GrossProfit", fin.GrossProfit, 500000)
	assertInt64(t, "Profit", fin.Profit, 200000)
	assertInt64(t, "Equity", fin.Equity, 3000000)
	assertInt64(t, "Assets", fin.Assets, 5000000)
}

func TestParseXBRLNilFacts(t *testing.T) {
	xbrl := []byte(`<?xml version="1.0"?>
<xbrli:xbrl xmlns:xbrli="http://www.xbrl.org/2003/instance"
            xmlns:fsa="http://xbrl.dcca.dk/fsa"
            xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
  <xbrli:context id="ctx">
    <xbrli:entity><xbrli:identifier>1234</xbrli:identifier></xbrli:entity>
    <xbrli:period><xbrli:endDate>2024-12-31</xbrli:endDate></xbrli:period>
  </xbrli:context>
  <fsa:Revenue contextRef="ctx" xsi:nil="true"/>
  <fsa:Equity contextRef="ctx">100</fsa:Equity>
</xbrli:xbrl>`)

	fin, err := parseXBRL(xbrl, "2024-12-31")
	if err != nil {
		t.Fatalf("parseXBRL: %v", err)
	}
	if fin.Revenue != nil {
		t.Error("Revenue should be nil for xsi:nil fact")
	}
	assertInt64(t, "Equity", fin.Equity, 100)
}

func TestParseXBRLNoFiscalYearFilter(t *testing.T) {
	xbrl := []byte(`<?xml version="1.0"?>
<xbrli:xbrl xmlns:xbrli="http://www.xbrl.org/2003/instance"
            xmlns:fsa="http://xbrl.dcca.dk/fsa">
  <xbrli:context id="ctx">
    <xbrli:entity><xbrli:identifier>1234</xbrli:identifier></xbrli:entity>
    <xbrli:period><xbrli:endDate>2024-12-31</xbrli:endDate></xbrli:period>
  </xbrli:context>
  <fsa:ProfitLoss contextRef="ctx">42</fsa:ProfitLoss>
</xbrli:xbrl>`)

	fin, err := parseXBRL(xbrl, "")
	if err != nil {
		t.Fatalf("parseXBRL: %v", err)
	}
	assertInt64(t, "Profit", fin.Profit, 42)
}

func assertInt64(t *testing.T, label string, got *int64, want int64) {
	t.Helper()
	if got == nil {
		t.Errorf("%s: got nil, want %d", label, want)
		return
	}
	if *got != want {
		t.Errorf("%s: got %d, want %d", label, *got, want)
	}
}

const testReport = `<xbrli:xbrl xmlns:xbrli="http://www.xbrl.org/2003/instance" xmlns:fsa="http://xbrl.dcca.dk/fsa" xmlns:ifrs-full="https://xbrl.ifrs.org/taxonomy/2024-03-27/ifrs-full">
  <xbrli:context id="q4"><xbrli:period><xbrli:startDate>2024-10-01</xbrli:startDate><xbrli:endDate>2024-12-31</xbrli:endDate></xbrli:period></xbrli:context>
  <xbrli:context id="year"><xbrli:period><xbrli:startDate>2024-01-01</xbrli:startDate><xbrli:endDate>2024-12-31</xbrli:endDate></xbrli:period></xbrli:context>
  <xbrli:context id="end"><xbrli:period><xbrli:instant>2024-12-31</xbrli:instant></xbrli:period></xbrli:context>
  <xbrli:unit id="u"><xbrli:measure>iso4217:EUR</xbrli:measure></xbrli:unit>
  FACTS
</xbrli:xbrl>`

func TestParseXBRLIFRS(t *testing.T) {
	doc := strings.Replace(testReport, "FACTS", `
		<ifrs-full:Revenue contextRef="q4" unitRef="u">25</ifrs-full:Revenue>
		<ifrs-full:Revenue contextRef="year" unitRef="u">100</ifrs-full:Revenue>
		<ifrs-full:GrossProfit contextRef="year" unitRef="u">60</ifrs-full:GrossProfit>
		<ifrs-full:Assets contextRef="end" unitRef="u">500</ifrs-full:Assets>`, 1)
	fin, err := parseXBRL([]byte(doc), "2024-12-31")
	if err != nil {
		t.Fatal(err)
	}
	assertInt64(t, "Revenue", fin.Revenue, 100) // the full year, not its last quarter
	assertInt64(t, "GrossProfit", fin.GrossProfit, 60)
	assertInt64(t, "Assets", fin.Assets, 500)
	if fin.Currency != "EUR" {
		t.Errorf("Currency = %q, want EUR", fin.Currency)
	}
}

func testFiling(yearEnd string, docs ...string) map[string]any {
	var list []any
	for i := 0; i < len(docs); i += 3 {
		list = append(list, map[string]any{"dokumentType": docs[i], "dokumentMimeType": docs[i+1], "dokumentUrl": docs[i+2]})
	}
	return map[string]any{"regnskab": map[string]any{"regnskabsperiode": map[string]any{"slutDato": yearEnd}}, "dokumenter": list}
}

func TestFinancialsFromFiling(t *testing.T) {
	figures := strings.Replace(testReport, "FACTS", `
		<fsa:ProfitLoss contextRef="year" unitRef="u">10</fsa:ProfitLoss>
		<fsa:Equity contextRef="end" unitRef="u">20</fsa:Equity>
		<fsa:Assets contextRef="end" unitRef="u">30</fsa:Assets>`, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/figures":
			_, _ = w.Write([]byte(figures))
		case "/empty":
			_, _ = w.Write([]byte(testReport))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := &Client{http: srv.Client()}
	const xhtml, xml, pdf = "application/xhtml+xml", "application/xml", "application/pdf"
	u := srv.URL

	tests := []struct {
		name           string
		filing         map[string]any
		wantProfit     bool
		wantPDFOnly    bool
		wantUnreadable bool
		wantDocument   string
		wantErr        bool
	}{
		{name: "xhtml listed before xml",
			filing:     testFiling("2024-12-31", "AARSRAPPORT", xhtml, u+"/xhtml", "AARSRAPPORT", xml, u+"/figures"),
			wantProfit: true},
		{name: "figures only in the ESEF instance",
			filing:     testFiling("2024-12-31", "AARSRAPPORT_ESEF", xml, u+"/figures", "AARSRAPPORT", xml, u+"/empty"),
			wantProfit: true},
		{name: "first document missing, second readable",
			filing:     testFiling("2024-12-31", "AARSRAPPORT", xml, u+"/gone", "AARSRAPPORT_ESEF", xml, u+"/figures"),
			wantProfit: true},
		{name: "no figures",
			filing:         testFiling("2024-12-31", "AARSRAPPORT", xml, u+"/empty", "AARSRAPPORT", xhtml, u+"/xhtml"),
			wantUnreadable: true, wantDocument: u + "/xhtml"},
		{name: "xhtml only",
			filing:         testFiling("2024-12-31", "AARSRAPPORT", xhtml, u+"/xhtml"),
			wantUnreadable: true, wantDocument: u + "/xhtml"},
		{name: "pdf only, ignoring another company's accounts",
			filing:      testFiling("2024-12-31", "KONCERNREGNSKAB_FOR_OVERLIGGENDE_MODER", pdf, u+"/parent", "AARSRAPPORT", pdf, u+"/pdf"),
			wantPDFOnly: true, wantDocument: u + "/pdf"},
		{name: "download fails",
			filing:  testFiling("2024-12-31", "AARSRAPPORT", xml, u+"/gone"),
			wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fin, _, err := c.financialsFromFiling("12345678", tt.filing)
			if tt.wantErr {
				if err == nil || !strings.Contains(err.Error(), "2024-12-31") {
					t.Fatalf("err = %v, want one naming the fiscal year", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if (fin.Profit != nil) != tt.wantProfit || fin.PDFOnly != tt.wantPDFOnly || fin.Unreadable != tt.wantUnreadable {
				t.Errorf("got %+v", fin)
			}
			if fin.DocumentURL != tt.wantDocument {
				t.Errorf("DocumentURL = %q, want %q", fin.DocumentURL, tt.wantDocument)
			}
			if (fin.Warning != "") == tt.wantProfit {
				t.Errorf("Warning = %q", fin.Warning)
			}
		})
	}
}

func TestNoteLatestFigures(t *testing.T) {
	v := int64(1)
	list := []*Financials{
		{FiscalYearEnd: "2024-12-31", Unreadable: true, Warning: "unreadable"},
		{FiscalYearEnd: "2023-12-31", PDFOnly: true},
		{FiscalYearEnd: "2022-12-31", Profit: &v},
	}
	noteLatestFigures(list)
	if want := "unreadable; the most recent figures are for the fiscal year ending 2022-12-31"; list[0].Warning != want {
		t.Errorf("Warning = %q, want %q", list[0].Warning, want)
	}
}

func TestSortFilings(t *testing.T) {
	// Publication order: a late correction of 2022 arrives after the 2023 report.
	filings := []map[string]any{testFiling("2022-12-31", "a", "", "corrected"), testFiling("2023-12-31"), testFiling("2022-12-31", "a", "", "original")}
	sortFilings(filings)
	if got := filingFiscalYearEnd(filings[0]); got != "2023-12-31" {
		t.Errorf("newest = %s", got)
	}
	if got := filingDocs(filings[1])[0].url; got != "corrected" {
		t.Errorf("second = %s, want the correction first", got)
	}
}
