package tally

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/validation"
)

// TallyImportOutcome represents the parsed result of a Tally Prime Import Data XML response.
type TallyImportOutcome struct {
	Created         int    `json:"created"`
	Altered         int    `json:"altered"`
	Deleted         int    `json:"deleted"`
	Errors          int    `json:"errors"`
	Cancelled       int    `json:"cancelled"`
	Exceptions      int    `json:"exceptions"`
	LineError       string `json:"lineError"`
	LastVchID       string `json:"lastVchId"`
	LastMID         string `json:"lastMid"`
	MasterID        string `json:"masterId"`
	VoucherNumber   string `json:"voucherNumber"`
	Success         bool   `json:"success"`
	AlteredIncident bool   `json:"alteredIncident"`
}

type tallyImportEnvelope struct {
	XMLName xml.Name        `xml:"ENVELOPE"`
	Header  tallyImportHead `xml:"HEADER"`
	Body    tallyImportBody `xml:"BODY"`
}

type tallyImportHead struct {
	TallyRequest string `xml:"TALLYREQUEST"`
}

type tallyImportBody struct {
	ImportData tallyImportData `xml:"IMPORTDATA"`
}

type tallyImportData struct {
	RequestDesc tallyRequestDesc `xml:"REQUESTDESC"`
	RequestData tallyRequestData `xml:"REQUESTDATA"`
}

type tallyRequestDesc struct {
	ReportName      string               `xml:"REPORTNAME"`
	StaticVariables tallyStaticVariables `xml:"STATICVARIABLES"`
}

type tallyStaticVariables struct {
	SVCurrentCompany string `xml:"SVCURRENTCOMPANY"`
}

type tallyRequestData struct {
	TallyMessage tallyMessage `xml:"TALLYMESSAGE"`
}

type tallyMessage struct {
	XmlnsUDF string           `xml:"xmlns:UDF,attr"`
	Voucher  tallyXMLVoucher  `xml:"VOUCHER"`
}

type tallyXMLVoucher struct {
	RemoteID        string               `xml:"REMOTEID,attr,omitempty"`
	VchType         string               `xml:"VCHTYPE,attr"`
	Action          string               `xml:"ACTION,attr"`
	ObjView         string               `xml:"OBJVIEW,attr"`
	Date            string               `xml:"DATE"`
	EffectiveDate   string               `xml:"EFFECTIVEDATE"`
	VoucherTypeName string               `xml:"VOUCHERTYPENAME"`
	VoucherNumber   string               `xml:"VOUCHERNUMBER,omitempty"`
	PersistedView   string               `xml:"PERSISTEDVIEW"`
	IsInvoice       string               `xml:"ISINVOICE"`
	Reference       string               `xml:"REFERENCE,omitempty"`
	ReferenceDate   string               `xml:"REFERENCEDATE,omitempty"`
	PartyLedgerName string               `xml:"PARTYLEDGERNAME,omitempty"`
	BillOfEntryNo   string               `xml:"BILLOFENTRYNO,omitempty"`
	BillOfEntryDate string               `xml:"BILLOFENTRYDATE,omitempty"`
	PortCode        string               `xml:"PORTCODE,omitempty"`
	Narration       string               `xml:"NARRATION"`
	LedgerEntries   []tallyXMLLedgerItem `xml:"ALLLEDGERENTRIES.LIST"`
}

type tallyXMLLedgerItem struct {
	LedgerName       string                   `xml:"LEDGERNAME"`
	IsDeemedPositive string                   `xml:"ISDEEMEDPOSITIVE"`
	IsPartyLedger    string                   `xml:"ISPARTYLEDGER"`
	Amount           string                   `xml:"AMOUNT"`
	BillAllocations  []tallyXMLBillAllocation `xml:"BILLALLOCATIONS.LIST,omitempty"`
}

type tallyXMLBillAllocation struct {
	Name     string `xml:"NAME"`
	BillType string `xml:"BILLTYPE"`
	Amount   string `xml:"AMOUNT"`
}

// BuildCreateVoucherXML serializes a whole-INR Accounting-mode TallyVoucherPreview into a
// Create-only Tally Prime Import Data XML payload using Go's encoding/xml escaping.
func BuildCreateVoucherXML(companyName string, preview models.TallyVoucherPreview, includeGSTR2B bool) ([]byte, error) {
	vchType := strings.TrimSpace(preview.VoucherType)
	if vchType == "" {
		return nil, fmt.Errorf("voucher type is required")
	}
	vchDate, err := toTallyYYYYMMDD(preview.VoucherDate)
	if err != nil {
		return nil, fmt.Errorf("invalid voucher date %q: %w", preview.VoucherDate, err)
	}

	var refDate string
	if strings.TrimSpace(preview.ReferenceDateNormalized) != "" {
		refDate, err = toTallyYYYYMMDD(preview.ReferenceDateNormalized)
		if err != nil {
			return nil, fmt.Errorf("invalid reference date %q: %w", preview.ReferenceDateNormalized, err)
		}
	} else if strings.TrimSpace(preview.InvoiceDateNormalized) != "" {
		refDate, err = toTallyYYYYMMDD(preview.InvoiceDateNormalized)
		if err != nil {
			return nil, fmt.Errorf("invalid invoice date %q: %w", preview.InvoiceDateNormalized, err)
		}
	}

	var entries []tallyXMLLedgerItem
	var drSum, crSum int64
	for _, line := range preview.Lines {
		if line.OmittedInXML {
			continue
		}
		ledgerName := strings.TrimSpace(line.Ledger)
		if ledgerName == "" {
			return nil, fmt.Errorf("voucher line ledger name is required")
		}
		if line.AmountINR <= 0 {
			return nil, fmt.Errorf("voucher line for ledger %q must have positive amount, got %d", ledgerName, line.AmountINR)
		}

		amountStr, isDeemedPositive, signedLineAmt, err := formatTallyDrCrAmount(line.DrCr, line.AmountINR)
		if err != nil {
			return nil, fmt.Errorf("invalid DrCr direction %q for ledger %q", line.DrCr, ledgerName)
		}
		if signedLineAmt < 0 {
			drSum += line.AmountINR
		} else {
			crSum += line.AmountINR
		}

		isPartyLedger := "No"
		if line.IsPartyLedger {
			isPartyLedger = "Yes"
		}

		bills, err := buildXMLBillAllocations(ledgerName, line, amountStr, signedLineAmt)
		if err != nil {
			return nil, err
		}

		entries = append(entries, tallyXMLLedgerItem{
			LedgerName:       ledgerName,
			IsDeemedPositive: isDeemedPositive,
			IsPartyLedger:    isPartyLedger,
			Amount:           amountStr,
			BillAllocations:  bills,
		})
	}

	if len(entries) < 2 {
		return nil, fmt.Errorf("voucher must have at least 2 non-omitted ledger lines, got %d", len(entries))
	}
	if drSum <= 0 || drSum != crSum {
		return nil, fmt.Errorf("voucher Dr/Cr imbalance: Dr=%d Cr=%d", drSum, crSum)
	}

	vch := tallyXMLVoucher{
		RemoteID:        strings.TrimSpace(preview.RemoteID),
		VchType:         vchType,
		Action:          "Create",
		ObjView:         "Accounting Voucher View",
		Date:            vchDate,
		EffectiveDate:   vchDate,
		VoucherTypeName: vchType,
		VoucherNumber:   strings.TrimSpace(preview.VoucherNumber),
		PersistedView:   "Accounting Voucher View",
		IsInvoice:       "No",
		Reference:       strings.TrimSpace(preview.PrimaryRefNo),
		ReferenceDate:   refDate,
		PartyLedgerName: strings.TrimSpace(preview.PartyLedgerName),
		Narration:       preview.Narration,
		LedgerEntries:   entries,
	}

	if includeGSTR2B {
		vch.BillOfEntryNo = strings.TrimSpace(preview.BENumber)
		if strings.TrimSpace(preview.BEDateNormalized) != "" {
			beDate, beErr := toTallyYYYYMMDD(preview.BEDateNormalized)
			if beErr != nil {
				return nil, fmt.Errorf("invalid BE date %q: %w", preview.BEDateNormalized, beErr)
			}
			vch.BillOfEntryDate = beDate
		}
		vch.PortCode = strings.TrimSpace(preview.PortCode)
	}

	env := tallyImportEnvelope{
		Header: tallyImportHead{
			TallyRequest: "Import Data",
		},
		Body: tallyImportBody{
			ImportData: tallyImportData{
				RequestDesc: tallyRequestDesc{
					ReportName: "Vouchers",
					StaticVariables: tallyStaticVariables{
						SVCurrentCompany: strings.TrimSpace(companyName),
					},
				},
				RequestData: tallyRequestData{
					TallyMessage: tallyMessage{
						XmlnsUDF: "TallyUDF",
						Voucher:  vch,
					},
				},
			},
		},
	}

	out, err := xml.MarshalIndent(env, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal Tally XML: %w", err)
	}
	return append(out, '\n'), nil
}

func formatTallyDrCrAmount(drCr string, amountINR int64) (amountStr, isDeemedPositive string, signedAmount int64, err error) {
	switch strings.TrimSpace(drCr) {
	case "Dr":
		return fmt.Sprintf("-%d", amountINR), "Yes", -amountINR, nil
	case "Cr":
		return strconv.FormatInt(amountINR, 10), "No", amountINR, nil
	default:
		return "", "", 0, fmt.Errorf("invalid DrCr direction %q", drCr)
	}
}

func buildXMLBillAllocations(ledgerName string, line models.TallyVoucherLine, fallbackAmountStr string, lineSignedAmount int64) ([]tallyXMLBillAllocation, error) {
	if !line.IsBillwiseOn {
		return nil, nil
	}
	if len(line.BillAllocations) == 0 {
		refNo := strings.TrimSpace(line.RefNo)
		if refNo == "" {
			return nil, fmt.Errorf("bill-wise ledger %q requires a reference number", ledgerName)
		}
		billType := strings.TrimSpace(line.RefType)
		if billType == "" {
			billType = "New Ref"
		}
		return []tallyXMLBillAllocation{
			{
				Name:     refNo,
				BillType: billType,
				Amount:   fallbackAmountStr,
			},
		}, nil
	}

	bills := make([]tallyXMLBillAllocation, 0, len(line.BillAllocations))
	var signedAllocSum int64
	for _, alloc := range line.BillAllocations {
		allocRefNo := strings.TrimSpace(alloc.RefNo)
		if allocRefNo == "" {
			return nil, fmt.Errorf("bill-wise ledger %q allocation requires a reference number", ledgerName)
		}
		if alloc.AmountINR <= 0 {
			return nil, fmt.Errorf("bill allocation for ledger %q ref %q must have positive amount, got %d", ledgerName, allocRefNo, alloc.AmountINR)
		}
		allocAmtStr, _, allocSigned, err := formatTallyDrCrAmount(alloc.DrCr, alloc.AmountINR)
		if err != nil {
			return nil, fmt.Errorf("bill allocation for ledger %q ref %q: %w", ledgerName, allocRefNo, err)
		}
		allocBillType := strings.TrimSpace(alloc.RefType)
		if allocBillType == "" {
			allocBillType = "New Ref"
		}
		signedAllocSum += allocSigned
		bills = append(bills, tallyXMLBillAllocation{
			Name:     allocRefNo,
			BillType: allocBillType,
			Amount:   allocAmtStr,
		})
	}
	if signedAllocSum != lineSignedAmount {
		return nil, fmt.Errorf("bill allocation signed sum (%d) does not match line signed amount (%d) for ledger %q", signedAllocSum, lineSignedAmount, ledgerName)
	}
	return bills, nil
}

// ParseImportResponse parses Tally Prime's Import Data XML response across both <RESPONSE>
// and <ENVELOPE>...<IMPORTRESULT> variants and applies strict create-only outcome rules.
func ParseImportResponse(body []byte) (TallyImportOutcome, error) {
	trimmed := bytes.TrimSpace(sanitizeTallyXML(body))
	if len(trimmed) == 0 {
		return TallyImportOutcome{}, fmt.Errorf("empty Tally XML response")
	}

	dec := xml.NewDecoder(bytes.NewReader(trimmed))
	var outcome TallyImportOutcome
	var lineErrors []string
	var recognized bool

	for {
		tok, err := dec.Token()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return TallyImportOutcome{}, fmt.Errorf("invalid Tally XML response: %w", err)
		}

		start, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		tag := strings.ToUpper(strings.TrimSpace(start.Name.Local))
		switch tag {
		case "RESPONSE", "IMPORTRESULT":
			recognized = true
		case "CREATED":
			recognized = true
			if val, ok := readElementText(dec, start); ok {
				outcome.Created = parseIntDefault(val)
			}
		case "ALTERED":
			recognized = true
			if val, ok := readElementText(dec, start); ok {
				outcome.Altered = parseIntDefault(val)
			}
		case "DELETED":
			recognized = true
			if val, ok := readElementText(dec, start); ok {
				outcome.Deleted = parseIntDefault(val)
			}
		case "ERRORS":
			recognized = true
			if val, ok := readElementText(dec, start); ok {
				outcome.Errors = parseIntDefault(val)
			}
		case "CANCELLED":
			recognized = true
			if val, ok := readElementText(dec, start); ok {
				outcome.Cancelled = parseIntDefault(val)
			}
		case "EXCEPTIONS":
			recognized = true
			if val, ok := readElementText(dec, start); ok {
				outcome.Exceptions = parseIntDefault(val)
			}
		case "LINEERROR":
			recognized = true
			if val, ok := readElementText(dec, start); ok && val != "" {
				lineErrors = append(lineErrors, val)
			}
		case "LASTVCHID":
			if val, ok := readElementText(dec, start); ok {
				outcome.LastVchID = val
			}
		case "LASTMID":
			if val, ok := readElementText(dec, start); ok {
				outcome.LastMID = val
			}
		case "VCHNUMBER", "VOUCHERNUMBER":
			if val, ok := readElementText(dec, start); ok && outcome.VoucherNumber == "" {
				outcome.VoucherNumber = val
			}
		}
	}

	if !recognized {
		return TallyImportOutcome{}, fmt.Errorf("unrecognized Tally import response XML")
	}

	if len(lineErrors) > 0 {
		outcome.LineError = strings.Join(lineErrors, "; ")
	}
	outcome.MasterID = firstNonEmpty(outcome.LastVchID, outcome.LastMID)
	outcome.AlteredIncident = outcome.Altered > 0
	outcome.Success = outcome.Created == 1 &&
		outcome.Altered == 0 &&
		outcome.Errors == 0 &&
		outcome.Exceptions == 0 &&
		outcome.LineError == ""

	return outcome, nil
}

func readElementText(dec *xml.Decoder, start xml.StartElement) (string, bool) {
	var text string
	if err := dec.DecodeElement(&text, &start); err != nil {
		return "", false
	}
	return strings.TrimSpace(text), true
}

func parseIntDefault(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0
	}
	return n
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func toTallyYYYYMMDD(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("date is empty")
	}
	if len(trimmed) == 8 {
		if t, err := time.Parse("20060102", trimmed); err == nil {
			return t.Format("20060102"), nil
		}
	}
	norm, err := validation.NormalizeDate(trimmed)
	if err != nil {
		return "", err
	}
	if norm == "" {
		return "", fmt.Errorf("date is empty")
	}
	t, err := time.Parse("2006-01-02", norm)
	if err != nil {
		return "", err
	}
	return t.Format("20060102"), nil
}

var (
	numericCharRefPattern = regexp.MustCompile(`&#(?:[xX]([0-9a-fA-F]+)|([0-9]+));`)
	utf16DeclPattern      = regexp.MustCompile(`(?i)(<\?xml[^>]*encoding\s*=\s*["'])UTF-16(?:LE|BE)?(["'][^>]*\?>)`)
)

func isValidXMLChar(r rune) bool {
	return r == 0x09 || r == 0x0A || r == 0x0D ||
		(r >= 0x20 && r <= 0xD7FF) ||
		(r >= 0xE000 && r <= 0xFFFD) ||
		(r >= 0x10000 && r <= 0x10FFFF)
}

// sanitizeTallyXML normalizes UTF-16 Tally XML payloads to UTF-8 and strips XML 1.0
// illegal control characters (such as Tally's U+0004 / &#4; marker) both as raw bytes
// and as numeric character references so Go's strict XML decoder parses Tally exports reliably.
func sanitizeTallyXML(raw []byte) []byte {
	if len(raw) == 0 {
		return nil
	}

	b := raw
	// Strip UTF-8 BOM or decode UTF-16 BOM.
	if bytes.HasPrefix(b, []byte{0xEF, 0xBB, 0xBF}) {
		b = b[3:]
	} else if bytes.HasPrefix(b, []byte{0xFF, 0xFE}) {
		b = decodeTallyUTF16(b[2:], binary.LittleEndian)
		b = utf16DeclPattern.ReplaceAll(b, []byte(`${1}UTF-8${2}`))
	} else if bytes.HasPrefix(b, []byte{0xFE, 0xFF}) {
		b = decodeTallyUTF16(b[2:], binary.BigEndian)
		b = utf16DeclPattern.ReplaceAll(b, []byte(`${1}UTF-8${2}`))
	}

	// Remove illegal XML 1.0 numeric character references (e.g. &#4;, &#x04;).
	b = numericCharRefPattern.ReplaceAllFunc(b, func(match []byte) []byte {
		sub := numericCharRefPattern.FindSubmatch(match)
		if len(sub) < 3 {
			return match
		}
		var code uint64
		var err error
		if len(sub[1]) > 0 {
			code, err = strconv.ParseUint(string(sub[1]), 16, 32)
		} else {
			code, err = strconv.ParseUint(string(sub[2]), 10, 32)
		}
		if err != nil {
			return match
		}
		if !isValidXMLChar(rune(code)) {
			return nil
		}
		return match
	})

	// Strip raw illegal XML 1.0 control bytes/runes while preserving valid UTF-8 runes.
	s := strings.Map(func(r rune) rune {
		if !isValidXMLChar(r) {
			return -1
		}
		return r
	}, string(b))
	return []byte(s)
}

func decodeTallyUTF16(data []byte, order binary.ByteOrder) []byte {
	n := len(data) / 2
	u16 := make([]uint16, 0, n)
	for i := 0; i+1 < len(data); i += 2 {
		u16 = append(u16, order.Uint16(data[i:i+2]))
	}
	return []byte(string(utf16.Decode(u16)))
}
