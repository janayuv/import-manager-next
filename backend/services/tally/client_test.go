package tally

import (
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestValidateTallyServerURL_LoopbackLANAndMetadataSSRF(t *testing.T) {
	allowed := []string{
		"http://localhost:9000",
		"http://127.0.0.1:9000",
		"http://[::1]:9000",
		"http://192.168.1.50:9000",
		"https://10.0.5.12:9000",
		"http://172.16.4.20:9000",
	}
	for _, raw := range allowed {
		if err := ValidateTallyServerURL(raw); err != nil {
			t.Errorf("expected allowed URL %q to pass, got error: %v", raw, err)
		}
	}

	rejected := []string{
		"",
		"   ",
		"http://169.254.169.254:9000",
		"http://169.254.1.1:9000",
		"http://8.8.8.8:9000",
		"http://1.1.1.1:9000",
		"ftp://localhost:9000",
		"file:///etc/passwd",
		"http://0.0.0.0:9000",
		"http://[::ffff:169.254.169.254]:9000",
		"http://[::ffff:8.8.8.8]:9000",
	}
	for _, raw := range rejected {
		if err := ValidateTallyServerURL(raw); err == nil {
			t.Errorf("expected rejected URL %q to fail validation", raw)
		}
	}

	// Injectable DNS resolver tests (SSRF & metadata hostname protection)
	lanResolver := func(host string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("192.168.1.50")}, nil
	}
	if err := ValidateTallyServerURLWithLookup("http://accounts-pc:9000", lanResolver); err != nil {
		t.Errorf("expected LAN hostname to pass with private IP resolution, got: %v", err)
	}

	publicResolver := func(host string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("8.8.8.8")}, nil
	}
	if err := ValidateTallyServerURLWithLookup("http://evil-public:9000", publicResolver); err == nil {
		t.Errorf("expected hostname resolving to public IP 8.8.8.8 to be rejected")
	}

	metadataResolver := func(host string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("192.168.1.50"), net.ParseIP("169.254.169.254")}, nil
	}
	if err := ValidateTallyServerURLWithLookup("http://dual-home:9000", metadataResolver); err == nil {
		t.Errorf("expected hostname resolving to any link-local metadata IP to be rejected")
	}
}

type xmlNode struct {
	XMLName xml.Name
	Attrs   []xml.Attr `xml:",any,attr"`
	Content string     `xml:",chardata"`
	Nodes   []xmlNode  `xml:",any"`
}

func normalizeXMLTree(t *testing.T, raw []byte) xmlNode {
	t.Helper()
	var root xmlNode
	if err := xml.Unmarshal(raw, &root); err != nil {
		t.Fatalf("failed to unmarshal XML for structural diff: %v\nXML:\n%s", err, string(raw))
	}
	return cleanXMLNode(root)
}

func cleanXMLNode(n xmlNode) xmlNode {
	n.Content = strings.TrimSpace(n.Content)
	cleaned := make([]xmlNode, 0, len(n.Nodes))
	for _, child := range n.Nodes {
		cleaned = append(cleaned, cleanXMLNode(child))
	}
	n.Nodes = cleaned
	return n
}

func TestBuildCreateVoucherXML_GoldenDiffAndEscaping(t *testing.T) {
	// 1. Purchase (Invoice Entry) matches golden_purchase.xml structurally
	invPreview, err := BuildVoucherPreview(baseMapperInput(EntryKindInvoice))
	if err != nil {
		t.Fatalf("BuildVoucherPreview(INVOICE) failed: %v", err)
	}
	invXML, err := BuildCreateVoucherXML("Test Import Company", invPreview, false)
	if err != nil {
		t.Fatalf("BuildCreateVoucherXML(INVOICE) failed: %v", err)
	}
	goldenPurchaseBytes, err := os.ReadFile(filepath.Join("testdata", "golden_purchase.xml"))
	if err != nil {
		t.Fatalf("read golden_purchase.xml: %v", err)
	}
	gotInvTree := normalizeXMLTree(t, invXML)
	wantInvTree := normalizeXMLTree(t, goldenPurchaseBytes)
	if !reflect.DeepEqual(gotInvTree, wantInvTree) {
		t.Fatalf("generated Purchase XML does not match golden_purchase.xml.\nGot:\n%s\nWant:\n%s", string(invXML), string(goldenPurchaseBytes))
	}

	// 2. Import Purchases (BOE Entry) matches golden_import_purchases.xml structurally
	boePreview, err := BuildVoucherPreview(baseMapperInput(EntryKindBOE))
	if err != nil {
		t.Fatalf("BuildVoucherPreview(BOE) failed: %v", err)
	}
	boeXML, err := BuildCreateVoucherXML("Test Import Company", boePreview, true)
	if err != nil {
		t.Fatalf("BuildCreateVoucherXML(BOE) failed: %v", err)
	}
	goldenBOEBytes, err := os.ReadFile(filepath.Join("testdata", "golden_import_purchases.xml"))
	if err != nil {
		t.Fatalf("read golden_import_purchases.xml: %v", err)
	}
	gotBOETree := normalizeXMLTree(t, boeXML)
	wantBOETree := normalizeXMLTree(t, goldenBOEBytes)
	if !reflect.DeepEqual(gotBOETree, wantBOETree) {
		t.Fatalf("generated Import Purchases XML does not match golden_import_purchases.xml.\nGot:\n%s\nWant:\n%s", string(boeXML), string(goldenBOEBytes))
	}

	// 3. Escaping test (&, <, >, ", ' and newlines in supplier name and narration)
	escIn := baseMapperInput(EntryKindInvoice)
	escIn.SupplierLedgerName = `A & B Co., Ltd. <HQ> "East" 'Prime'`
	escIn.NarrationOverride = "Line1: A & B <tag>\nLine2: \"quoted\" 'single'"
	escPrev, err := BuildVoucherPreview(escIn)
	if err != nil {
		t.Fatalf("BuildVoucherPreview(escaping) failed: %v", err)
	}
	escXML, err := BuildCreateVoucherXML(`Comp & Co "1"`, escPrev, false)
	if err != nil {
		t.Fatalf("BuildCreateVoucherXML(escaping) failed: %v", err)
	}
	escStr := string(escXML)
	if strings.Contains(escStr, "A & B Co.") {
		t.Fatalf("expected unescaped '&' to be XML-escaped, got:\n%s", escStr)
	}
	// Round-trip parse must preserve exact special chars and newlines
	var env tallyImportEnvelope
	if err := xml.Unmarshal(escXML, &env); err != nil {
		t.Fatalf("escaped XML is not well-formed: %v", err)
	}
	v := env.Body.ImportData.RequestData.TallyMessage.Voucher
	if v.PartyLedgerName != `A & B Co., Ltd. <HQ> "East" 'Prime'` {
		t.Fatalf("PARTYLEDGERNAME round-trip mismatch: %q", v.PartyLedgerName)
	}
	if v.Narration != escIn.NarrationOverride {
		t.Fatalf("NARRATION round-trip mismatch: got %q want %q", v.Narration, escIn.NarrationOverride)
	}

	// 4. CEPA 0-INR Dr line omitted in XML, and BILLALLOCATIONS.LIST omitted when IsBillwiseOn == false
	cepaIn := baseMapperInput(EntryKindBOE)
	cepaIn.Context.Result.BCDTotal = 0
	cepaIn.Context.Result.SWSTotal = 0
	cepaIn.Context.Result.IGSTTotal = 50000
	cepaIn.Context.Result.CustomsDutyTotal = 50000
	cepaIn.AdvanceBillwise = false
	cepaPrev, err := BuildVoucherPreview(cepaIn)
	if err != nil {
		t.Fatalf("BuildVoucherPreview(CEPA) failed: %v", err)
	}
	cepaXML, err := BuildCreateVoucherXML("Test Import Company", cepaPrev, false)
	if err != nil {
		t.Fatalf("BuildCreateVoucherXML(CEPA) failed: %v", err)
	}
	cepaStr := string(cepaXML)
	if strings.Contains(cepaStr, "Customs Duty Paid(Raw Matl)") {
		t.Fatalf("expected 0-INR Customs Duty Paid line to be omitted in XML, got:\n%s", cepaStr)
	}
	if strings.Contains(cepaStr, "<BILLALLOCATIONS.LIST>") {
		t.Fatalf("expected BILLALLOCATIONS.LIST to be omitted when IsBillwiseOn == false, got:\n%s", cepaStr)
	}
	if strings.Contains(cepaStr, "<BILLOFENTRYNO>") {
		t.Fatalf("expected GSTR-2B tags omitted when includeGSTR2B == false, got:\n%s", cepaStr)
	}

	// 5. Reject unbalanced voucher XML
	unbalanced := invPreview
	unbalanced.Lines[1].AmountINR += 1
	if _, err := BuildCreateVoucherXML("Test Import Company", unbalanced, false); err == nil {
		t.Fatalf("expected unbalanced voucher to be rejected")
	}
}

func TestParseImportResponse_CreatedVsAlteredIncident(t *testing.T) {
	if _, err := ParseImportResponse([]byte("   ")); err == nil {
		t.Fatalf("expected empty response to return error")
	}
	if _, err := ParseImportResponse([]byte("<UNKNOWN/>")); err == nil {
		t.Fatalf("expected unrecognized XML response to return error")
	}
	createdXML := `<ENVELOPE><HEADER><VERSION>1</VERSION><STATUS>1</STATUS></HEADER><BODY><DATA><IMPORTRESULT><CREATED>1</CREATED><ALTERED>0</ALTERED><DELETED>0</DELETED><LASTVCHID>98765</LASTVCHID><LASTMID>98765</LASTMID><VCHNUMBER>PUR/26-27/042</VCHNUMBER><ERRORS>0</ERRORS><CANCELLED>0</CANCELLED><EXCEPTIONS>0</EXCEPTIONS></IMPORTRESULT></DATA></BODY></ENVELOPE>`
	out, err := ParseImportResponse([]byte(createdXML))
	if err != nil {
		t.Fatalf("ParseImportResponse(created) unexpected error: %v", err)
	}
	if !out.Success || out.AlteredIncident || out.Created != 1 || out.Altered != 0 || out.Errors != 0 {
		t.Fatalf("unexpected created outcome: %+v", out)
	}
	if out.MasterID != "98765" || out.VoucherNumber != "PUR/26-27/042" {
		t.Fatalf("expected MasterID=98765 and VoucherNumber=PUR/26-27/042, got %+v", out)
	}

	alteredXML := `<RESPONSE><CREATED>0</CREATED><ALTERED>1</ALTERED><ERRORS>0</ERRORS><LASTVCHID>555</LASTVCHID></RESPONSE>`
	outAlt, err := ParseImportResponse([]byte(alteredXML))
	if err != nil {
		t.Fatalf("ParseImportResponse(altered) unexpected error: %v", err)
	}
	if outAlt.Success || !outAlt.AlteredIncident || outAlt.Altered != 1 {
		t.Fatalf("expected AlteredIncident=true and Success=false, got %+v", outAlt)
	}

	errXML := `<ENVELOPE><BODY><DATA><IMPORTRESULT><CREATED>0</CREATED><ALTERED>0</ALTERED><ERRORS>1</ERRORS><LINEERROR>Ledger 'Missing Party' does not exist!</LINEERROR></IMPORTRESULT></DATA></BODY></ENVELOPE>`
	outErr, err := ParseImportResponse([]byte(errXML))
	if err != nil {
		t.Fatalf("ParseImportResponse(lineerror) unexpected error: %v", err)
	}
	if outErr.Success || outErr.AlteredIncident || outErr.Errors != 1 {
		t.Fatalf("expected Errors=1 and Success=false, got %+v", outErr)
	}
	if !strings.Contains(outErr.LineError, "Missing Party") {
		t.Fatalf("expected LineError containing 'Missing Party', got %q", outErr.LineError)
	}
}

func TestClient_MockHTTP_CollectionsAndTimeout(t *testing.T) {
	var seenRequests []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes, _ := io.ReadAll(r.Body)
		body := string(bodyBytes)
		seenRequests = append(seenRequests, body)

		w.Header().Set("Content-Type", "application/xml")
		switch {
		case strings.Contains(body, "ImpMgrLoadedCompanies"):
			_, _ = w.Write([]byte(`<ENVELOPE><BODY><DATA><COLLECTION>
				<COMPANY NAME="Test Import Company">
					<NAME>Test Import Company</NAME>
					<GUID>guid-abc-123</GUID>
					<BOOKSFROM>20260401</BOOKSFROM>
					<STARTINGFROM>20260401</STARTINGFROM>
					<ENDINGAT>20270331</ENDINGAT>
					<COMPANYNUMBER>10001</COMPANYNUMBER>
				</COMPANY>
			</COLLECTION></DATA></BODY></ENVELOPE>`))
		case strings.Contains(body, "ImpMgrLedgers"):
			_, _ = w.Write([]byte(`<ENVELOPE><BODY><DATA><COLLECTION>
				<LEDGER NAME="Seoul Steel Co., Ltd.">
					<NAME>Seoul Steel Co., Ltd.</NAME>
					<PARENT>Sundry Creditors</PARENT>
					<ISBILLWISEON>Yes</ISBILLWISEON>
				</LEDGER>
				<LEDGER NAME="Raw Materials - Imported">
					<NAME>Raw Materials - Imported</NAME>
					<PARENT>Purchase Accounts</PARENT>
					<ISBILLWISEON>No</ISBILLWISEON>
				</LEDGER>
			</COLLECTION></DATA></BODY></ENVELOPE>`))
		case strings.Contains(body, "ImpMgrVoucherTypes"):
			_, _ = w.Write([]byte(`<ENVELOPE><BODY><DATA><COLLECTION>
				<VOUCHERTYPE NAME="Purchase">
					<NAME>Purchase</NAME>
					<PARENT>Purchase</PARENT>
					<NUMBERINGMETHOD>Automatic</NUMBERINGMETHOD>
				</VOUCHERTYPE>
				<VOUCHERTYPE NAME="Import Purchases">
					<NAME>Import Purchases</NAME>
					<PARENT>Purchase</PARENT>
					<NUMBERINGMETHOD>Manual</NUMBERINGMETHOD>
				</VOUCHERTYPE>
			</COLLECTION></DATA></BODY></ENVELOPE>`))
		case strings.Contains(body, "ImpMgrPendingBills"):
			if !strings.Contains(body, "<CHILDOF>Customs Duty Advance</CHILDOF>") {
				t.Errorf("FetchPendingBills request must scope by <CHILDOF>:\n%s", body)
			}
			if strings.Contains(body, "<BELONGSTO>") {
				t.Errorf("FetchPendingBills request must not include <BELONGSTO>:\n%s", body)
			}
			_, _ = w.Write([]byte(`<ENVELOPE><BODY><DATA><COLLECTION>
				<BILL NAME="4808561/03.11.26">
					<NAME>4808561/03.11.26</NAME>
					<PARENT>Customs Duty Advance</PARENT>
					<BILLDATE>20261103</BILLDATE>
					<CLOSINGBALANCE>-325293.00</CLOSINGBALANCE>
				</BILL>
			</COLLECTION></DATA></BODY></ENVELOPE>`))
		case strings.Contains(body, "ImpMgrExistingVouchers"):
			if !strings.Contains(body, "<FILTER>") {
				t.Errorf("FindExistingVoucher request must contain <FILTER>:\n%s", body)
			}
			if strings.Contains(body, "Day Book") || strings.Contains(body, "DayBook") {
				t.Errorf("FindExistingVoucher must NOT export Day Book:\n%s", body)
			}
			_, _ = w.Write([]byte(`<ENVELOPE><BODY><DATA><COLLECTION>
				<VOUCHER>
					<MASTERID>777</MASTERID>
					<VOUCHERNUMBER>PUR/100</VOUCHERNUMBER>
					<VOUCHERTYPENAME>Purchase</VOUCHERTYPENAME>
					<DATE>20261216</DATE>
					<REFERENCE>CNF-2610-03/08.10.26</REFERENCE>
					<REMOTEID>IMPMGR-COMP-1-SHIP-1-INVOICE</REMOTEID>
					<AMOUNT>-1507369.00</AMOUNT>
				</VOUCHER>
			</COLLECTION></DATA></BODY></ENVELOPE>`))
		case strings.Contains(body, "Import Data"):
			_, _ = w.Write([]byte(`<RESPONSE><CREATED>1</CREATED><ALTERED>0</ALTERED><ERRORS>0</ERRORS><LASTVCHID>888</LASTVCHID><VCHNUMBER>IMP/1</VCHNUMBER></RESPONSE>`))
		default:
			t.Fatalf("unexpected request body:\n%s", body)
		}
	}))
	defer srv.Close()

	client, err := NewTallyClient(srv.URL, 2*time.Second, 2*time.Second)
	if err != nil {
		t.Fatalf("NewTallyClient failed: %v", err)
	}

	ctx := context.Background()
	companies, err := client.GetLoadedCompanies(ctx)
	if err != nil || len(companies) != 1 || companies[0].GUID != "guid-abc-123" || companies[0].BooksFrom != "2026-04-01" {
		t.Fatalf("unexpected companies: %+v (err=%v)", companies, err)
	}

	ledgers, err := client.FetchLedgers(ctx, "Test Import Company")
	if err != nil || len(ledgers) != 2 || !ledgers[0].IsBillwiseOn || ledgers[1].IsBillwiseOn {
		t.Fatalf("unexpected ledgers: %+v (err=%v)", ledgers, err)
	}

	vtypes, err := client.FetchVoucherTypes(ctx, "Test Import Company")
	if err != nil || len(vtypes) != 2 || vtypes[1].NumberingMethod != "Manual" {
		t.Fatalf("unexpected voucher types: %+v (err=%v)", vtypes, err)
	}

	bills, err := client.FetchPendingBills(ctx, "Test Import Company", "Customs Duty Advance")
	if err != nil || len(bills) != 1 || bills[0].PendingRupees != 325293 {
		t.Fatalf("unexpected pending bills: %+v (err=%v)", bills, err)
	}

	found, err := client.FindExistingVoucher(ctx, "Test Import Company", "2026-04-01", "2027-03-31", "Purchase", "IMPMGR-COMP-1-SHIP-1-INVOICE", "CNF-2610-03/08.10.26", 1507369)
	if err != nil || found == nil || found.MasterID != "777" || found.MatchedBy != "REMOTEID" {
		t.Fatalf("unexpected existing voucher: %+v (err=%v)", found, err)
	}

	outcome, err := client.SendCreateVoucher(ctx, []byte("<ENVELOPE><HEADER><TALLYREQUEST>Import Data</TALLYREQUEST></HEADER></ENVELOPE>"))
	if err != nil || !outcome.Success || outcome.MasterID != "888" {
		t.Fatalf("unexpected SendCreateVoucher outcome: %+v (err=%v)", outcome, err)
	}

	// Timeout classification check
	slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		_, _ = w.Write([]byte(`<RESPONSE><CREATED>1</CREATED></RESPONSE>`))
	}))
	defer slowSrv.Close()

	slowClient, err := NewTallyClient(slowSrv.URL, 50*time.Millisecond, 50*time.Millisecond)
	if err != nil {
		t.Fatalf("NewTallyClient(slow) failed: %v", err)
	}
	_, err = slowClient.SendCreateVoucher(ctx, []byte("<ENVELOPE/>"))
	if err == nil {
		t.Fatalf("expected timeout error from slow server")
	}
	var netErr net.Error
	if !errors.Is(err, context.DeadlineExceeded) && !(errors.As(err, &netErr) && netErr.Timeout()) {
		t.Fatalf("expected context.DeadlineExceeded or net.Error timeout, got: %T %v", err, err)
	}

	// Secondary voucher field match + redirect rejection check
	secSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "http://169.254.169.254/latest/meta-data", http.StatusFound)
			return
		}
		_, _ = w.Write([]byte(`<ENVELOPE><BODY><DATA><COLLECTION>
			<VOUCHER>
				<MASTERID>991</MASTERID>
				<VOUCHERNUMBER>PUR/202</VOUCHERNUMBER>
				<VOUCHERTYPENAME>Purchase</VOUCHERTYPENAME>
				<DATE>20261216</DATE>
				<REFERENCE>INV-99/01.12.26</REFERENCE>
				<REMOTEID>OTHER-REMOTE</REMOTEID>
				<AMOUNT>-25000.00</AMOUNT>
			</VOUCHER>
		</COLLECTION></DATA></BODY></ENVELOPE>`))
	}))
	defer secSrv.Close()

	secClient, err := NewTallyClient(secSrv.URL, time.Second, time.Second)
	if err != nil {
		t.Fatalf("NewTallyClient(sec) failed: %v", err)
	}
	secFound, err := secClient.FindExistingVoucher(ctx, "Test", "2026-04-01", "2027-03-31", "Purchase", "IMPMGR-NO-MATCH", "INV-99/01.12.26", 25000)
	if err != nil || secFound == nil || secFound.MatchedBy != "VOUCHER_FIELDS" || secFound.MasterID != "991" {
		t.Fatalf("expected VOUCHER_FIELDS secondary match, got %+v (err=%v)", secFound, err)
	}
	notFound, err := secClient.FindExistingVoucher(ctx, "Test", "2026-04-01", "2027-03-31", "Purchase", "IMPMGR-NO-MATCH", "INV-99/01.12.26", 99999)
	if err != nil || notFound != nil {
		t.Fatalf("expected nil when amount differs, got %+v (err=%v)", notFound, err)
	}

	redirClient, err := NewTallyClient(secSrv.URL+"/redirect", time.Second, time.Second)
	if err != nil {
		t.Fatalf("NewTallyClient(redir) failed: %v", err)
	}
	if _, err := redirClient.GetLoadedCompanies(ctx); err == nil {
		t.Fatalf("expected redirect to metadata IP to be blocked")
	}
}

func TestClient_TDLExportLineError(t *testing.T) {
	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes, _ := io.ReadAll(r.Body)
		body := string(bodyBytes)
		w.Header().Set("Content-Type", "application/xml")
		if strings.Contains(body, "ImpMgrLedgers") {
			_, _ = w.Write([]byte(`<ENVELOPE><HEADER><VERSION>1</VERSION><STATUS>0</STATUS></HEADER><BODY><DATA></DATA></BODY></ENVELOPE>`))
			return
		}
		_, _ = w.Write([]byte(`<ENVELOPE><HEADER><VERSION>1</VERSION><STATUS>0</STATUS></HEADER><BODY><DATA><LINEERROR>Company 'Missing Co' is not loaded</LINEERROR></DATA></BODY></ENVELOPE>`))
	}))
	defer errSrv.Close()

	client, err := NewTallyClient(errSrv.URL, time.Second, time.Second)
	if err != nil {
		t.Fatalf("NewTallyClient failed: %v", err)
	}

	ctx := context.Background()
	found, err := client.FindExistingVoucher(ctx, "Missing Co", "2026-04-01", "2027-03-31", "Purchase", "IMPMGR-1", "INV-1", 1000)
	if err == nil || found != nil {
		t.Fatalf("expected FindExistingVoucher to return error on <LINEERROR>, got found=%+v err=%v", found, err)
	}
	if !strings.Contains(err.Error(), "Company 'Missing Co' is not loaded") {
		t.Fatalf("expected error to include LINEERROR text, got: %v", err)
	}

	if _, err := client.FetchLedgers(ctx, "Missing Co"); err == nil {
		t.Fatalf("expected FetchLedgers to fail when STATUS=0 with no collection data")
	}
}

func TestClient_MultiIPFallback(t *testing.T) {
	// httptest.NewServer listens on IPv4 127.0.0.1 only (not ::1).
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write([]byte(`<ENVELOPE><HEADER><STATUS>1</STATUS></HEADER><BODY><DATA><COLLECTION>
			<COMPANY NAME="Fallback Co"><NAME>Fallback Co</NAME><GUID>guid-fb</GUID></COMPANY>
		</COLLECTION></DATA></BODY></ENVELOPE>`))
	}))
	defer srv.Close()

	parsedURL, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("parse test server URL: %v", err)
	}
	hostURL := "http://tally-localhost:" + parsedURL.Port()

	client, err := NewTallyClient(
		hostURL,
		2*time.Second,
		2*time.Second,
		WithHostLookup(func(host string) ([]net.IP, error) {
			return []net.IP{net.ParseIP("::1"), net.ParseIP("127.0.0.1")}, nil
		}),
	)
	if err != nil {
		t.Fatalf("NewTallyClient(multi-IP) failed: %v", err)
	}

	companies, err := client.GetLoadedCompanies(context.Background())
	if err != nil {
		t.Fatalf("expected multi-IP DialContext fallback from ::1 to 127.0.0.1 to succeed, got: %v", err)
	}
	if len(companies) != 1 || companies[0].GUID != "guid-fb" {
		t.Fatalf("unexpected companies from fallback server: %+v", companies)
	}
}

func TestClient_SanitizeTallyControlChars(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes, _ := io.ReadAll(r.Body)
		body := string(bodyBytes)
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		switch {
		case strings.Contains(body, "ImpMgrLedgers"):
			// Real Tally responses frequently contain &#4; (U+0004), &#x04;, and raw 0x04 control bytes.
			payload := "<ENVELOPE><HEADER><STATUS>1</STATUS></HEADER><BODY><DATA><COLLECTION>" +
				"<LEDGER NAME=\"CNF Co., LTD.\x04\"><NAME>CNF Co., LTD.&#4;</NAME><PARENT>&#4; Sundry Creditors&#x04;</PARENT><ISBILLWISEON>Yes</ISBILLWISEON></LEDGER>" +
				"<LEDGER NAME=\"Cash&#x0B;Drawer\"><NAME>CashDrawer\tOK</NAME><PARENT>&#4; Cash-in-Hand</PARENT><ISBILLWISEON>No</ISBILLWISEON></LEDGER>" +
				"</COLLECTION></DATA></BODY></ENVELOPE>"
			_, _ = w.Write([]byte(payload))
		case strings.Contains(body, "IMPORTDATA"):
			_, _ = w.Write([]byte("<RESPONSE><CREATED>1</CREATED><ALTERED>0</ALTERED><ERRORS>0</ERRORS><LASTVCHID>901&#4;</LASTVCHID></RESPONSE>"))
		default:
			_, _ = w.Write([]byte("<ENVELOPE><HEADER><STATUS>1</STATUS></HEADER><BODY><DATA><COLLECTION/></DATA></BODY></ENVELOPE>"))
		}
	}))
	defer srv.Close()

	client, err := NewTallyClient(srv.URL, 2*time.Second, 2*time.Second)
	if err != nil {
		t.Fatalf("NewTallyClient failed: %v", err)
	}

	ledgers, err := client.FetchLedgers(context.Background(), "Inzi Controls India Ltd (24-26)")
	if err != nil {
		t.Fatalf("expected FetchLedgers with U+0004 / &#4; control chars to succeed, got: %v", err)
	}
	if len(ledgers) != 2 {
		t.Fatalf("expected 2 sanitized ledgers, got %d (%+v)", len(ledgers), ledgers)
	}
	if ledgers[0].Name != "CNF Co., LTD." || ledgers[0].ParentGroup != "Sundry Creditors" || !ledgers[0].IsBillwiseOn {
		t.Fatalf("unexpected sanitized ledger[0]: %+v", ledgers[0])
	}
	if ledgers[1].Name != "CashDrawer\tOK" || ledgers[1].ParentGroup != "Cash-in-Hand" {
		t.Fatalf("expected valid tab char preserved and control chars stripped on ledger[1]: %+v", ledgers[1])
	}

	outcome, err := client.SendCreateVoucher(context.Background(), []byte(`<ENVELOPE><BODY><IMPORTDATA/></BODY></ENVELOPE>`))
	if err != nil {
		t.Fatalf("expected SendCreateVoucher with &#4; in response to parse cleanly, got: %v", err)
	}
	if !outcome.Success || outcome.MasterID != "901" {
		t.Fatalf("unexpected outcome after sanitization: %+v", outcome)
	}

	// Verify UTF-16LE BOM + encoding="UTF-16" + &#4; sanitization directly.
	utf16XML := `<?xml version="1.0" encoding="UTF-16"?><RESPONSE><CREATED>1</CREATED><ALTERED>0</ALTERED><ERRORS>0</ERRORS><LASTVCHID>902&#4;</LASTVCHID></RESPONSE>`
	var utf16Bytes []byte
	utf16Bytes = append(utf16Bytes, 0xFF, 0xFE)
	for _, r := range utf16XML {
		utf16Bytes = append(utf16Bytes, byte(r), byte(r>>8))
	}
	utf16Outcome, err := ParseImportResponse(utf16Bytes)
	if err != nil {
		t.Fatalf("expected UTF-16LE response with &#4; to parse cleanly, got: %v", err)
	}
	if !utf16Outcome.Success || utf16Outcome.MasterID != "902" {
		t.Fatalf("unexpected UTF-16LE outcome: %+v", utf16Outcome)
	}
}
