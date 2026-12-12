package boe_entry_test

import (
	"math"
	"testing"

	"github.com/janayuv/import-manager-next/backend/services/boe_entry"
)

// licenceFixture mirrors an ICEGATE OOC copy whose F. LICENCE DETAILS table lists 17 RoDTEP (CODE RD)
// debits across two items, shares scrip numbers between items, omits QTY/UQC on most rows, carries
// 2-decimal DEBIT DUTY values and spans a page break.
const licenceFixture = `
INDIAN CUSTOMS
BILL OF ENTRY FOR HOME CONSUMPTION
INMAA4 7012345 02/12/2026 H
OOC COPY
PART - I - BILL OF ENTRY SUMMARY
1.S.NO 2.INVOICE NO 3.INV. AMT 4.CUR
1 KWC-261120-001 50000 USD
1 USD=88.5INR

PART - III - DUTIES
1.INVSNO 2.ITEMSN 3.CTH 4.CETH 5.ITEM DESCRIPTION
1 1 87089900 NOEXCISE ACOUSTIC ASSY- AIR ( BA K1.0)INDIA-53130471 N N N N
11.UPI 12.COO 13.C.QTY 14.C.UQC 15.S.QTY 16.S.UQC
12.5 KR 2000 PCS 300 KGS S N N
29.ASSESS VALUE 30. TOTAL DUTY
2608425 676966.3
Rate 10 10 18 0 0
Amount 260842.5 26084.3 516123.3 0 0

1.INVSNO 2.ITEMSN 3.CTH 4.CETH 5.ITEM DESCRIPTION
1 2 87089900 NOEXCISE HOSE AIR INTAKE-28138-GB500-R2.2(40193750) N N N N
11.UPI 12.COO 13.C.QTY 14.C.UQC 15.S.QTY 16.S.UQC
9 KR 1000 PCS 200 KGS S N N
29.ASSESS VALUE 30. TOTAL DUTY
542444.8 140775.4
Rate 10 10 18 0 0
Amount 54244.5 5424.5 107403.1 0 0

PART - IV - ADDITIONAL DETAILS
F. LICENCE DETAILS
1.INVSNO 2.ITMSNO 3.LIC SLNO 4.LIC NO 5.LIC DATE 6.CODE 7.PORT 8.DEBIT VALUE 9.QTY 10.UQC 11.DEBIT DUTY
1 1 1 2504034151 12/11/2025 RD INMAA4 33890 3389
1 1 2 2504034152 12/11/2025 RD INMAA4 250000 25000.25
1 1 3 2504034153 14-NOV-25 RD INMAA4 300000 30000
1 1 4 2504034154 14-NOV-25 RD INMAA4 300000 30000
1 1 5 2504034155 14-NOV-25 RD INMAA4 300000 30000
1 1 6 2504034156 20/11/2025 RD INMAA4 300000 30000
1 1 7 2504034157 20/11/2025 RD INMAA4 300000 30000
Page 3 of 4
VERIFY USING ICETRAK APP
PART - IV - ADDITIONAL DETAILS
1.INVSNO 2.ITMSNO 3.LIC SLNO 4.LIC NO 5.LIC DATE 6.CODE 7.PORT 8.DEBIT VALUE 9.QTY 10.UQC 11.DEBIT DUTY
1 1 8 2504034158 20/11/2025 RD INMAA4 300000 30000
1 1 9 2504034159 21/11/2025 RD INMAA4 300000 30000
1 1 10 2504034160 21/11/2025 RD INMAA4 224532.5 22453.25
1 2 1 2504034160 21/11/2025 RD INMAA4 1010 1.01
1 2 2 2504034151 12/11/2025 RD INMAA4 200000 20000
1 2 3 2504034161 25/11/2025 RD INMAA4 100000 10000
1 2 4 2504034162 25/11/2025 RD INMAA4 100000 10000
1 2 5 2504034163 25/11/2025 RD INMAA4 100000 10000
1 2 6 2504034164 25/11/2025 RD INMAA4 100000 10000 KGS 4243.47
1 2 7 2504034165 26/11/2025 RD INMAA4 0 0
G. CERTIFICATE DETAILS
1 1 ORC COO KR K032-26-0623402|021120
`

func TestParseICEGATEBOEText_LicenceDetailsRoDTEP(t *testing.T) {
	doc := boe_entry.ParseICEGATEBOEText(licenceFixture)
	if len(doc.RoDTEPDebits) != 17 {
		t.Fatalf("expected 17 licence rows, got %d: %+v", len(doc.RoDTEPDebits), doc.RoDTEPDebits)
	}
	first := doc.RoDTEPDebits[0]
	if first.InvoiceSrNo != 1 || first.ItemSrNo != 1 || first.LicSrNo != 1 || first.LicNo != "2504034151" ||
		first.LicDate != "2025-11-12" || first.SchemeCode != "RD" || first.PortCode != "INMAA4" ||
		first.DebitValueINR != 33890 || first.DebitDutyINR != 3389 {
		t.Fatalf("unexpected first row: %+v", first)
	}
	if d := doc.RoDTEPDebits[2]; d.LicDate != "2025-11-14" {
		t.Fatalf("expected DD-MON-YY date normalized, got %q", d.LicDate)
	}

	var item1, item2 float64
	scripUse := map[string]int{}
	for _, d := range doc.RoDTEPDebits {
		scripUse[d.LicNo]++
		switch d.ItemSrNo {
		case 1:
			item1 += d.DebitDutyINR
		case 2:
			item2 += d.DebitDutyINR
		}
	}
	if math.Abs(item1-260842.5) > 0.001 {
		t.Fatalf("item 1 debit should equal its Gross BCD 260842.50, got %.2f", item1)
	}
	if math.Abs(item2-54244.48) > 0.001 {
		t.Fatalf("item 2 debit should be 54244.48, got %.2f", item2)
	}
	if scripUse["2504034151"] != 2 || scripUse["2504034160"] != 2 {
		t.Fatalf("expected shared scrips across items, got %v", scripUse)
	}

	withQty := doc.RoDTEPDebits[15]
	if withQty.Quantity != 10000 || withQty.Unit != "KGS" || withQty.DebitDutyINR != 4243.47 {
		t.Fatalf("expected QTY/UQC row parsed, got %+v", withQty)
	}

	if len(doc.Invoices) != 1 || len(doc.Invoices[0].Items) != 2 {
		t.Fatalf("unexpected invoice items: %+v", doc.Invoices)
	}
	for _, it := range doc.Invoices[0].Items {
		if it.CalculationMethod != "Rodtep" {
			t.Fatalf("item %d should be marked Rodtep, got %s", it.ItemSrNo, it.CalculationMethod)
		}
	}
}

func TestParseICEGATEBOEText_LicenceDetailsKeepsCEPA(t *testing.T) {
	text := `
INMAA1 4858782 04/11/2026 H
PART - III - DUTIES
1.INVSNO 2.ITEMSN 3.CTH 4.CETH 5.ITEM DESCRIPTION
1 1 87089900 NOEXCISE ACOUSTIC ASSY- AIR ( BA K1.0)INDIA-53130471 N N N N
11.UPI 12.COO 13.C.QTY 14.C.UQC 15.S.QTY 16.S.UQC
2678 KR 2520 PCS 307.44 KGS S N N
Notn No. 152/2009 009/2025 001/2017
PART - IV - ADDITIONAL DETAILS
F. LICENCE DETAILS
1.INVSNO 2.ITMSNO 3.LIC SLNO 4.LIC NO 5.LIC DATE 6.CODE 7.PORT 8.DEBIT VALUE 9.QTY 10.UQC 11.DEBIT DUTY
1 1 1 2504034151 12/11/2025 RD INMAA1 1000 100
DECLARATION
1 1 1 9999999999 12/11/2025 RD INMAA1 1000 100
`
	doc := boe_entry.ParseICEGATEBOEText(text)
	if len(doc.RoDTEPDebits) != 1 {
		t.Fatalf("rows after DECLARATION must be ignored, got %d", len(doc.RoDTEPDebits))
	}
	if doc.Invoices[0].Items[0].CalculationMethod != "CEPA" {
		t.Fatalf("CEPA must take precedence, got %s", doc.Invoices[0].Items[0].CalculationMethod)
	}
}
