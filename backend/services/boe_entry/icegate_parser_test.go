package boe_entry_test

import (
	"math"
	"testing"

	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/boe_entry"
)

type mockBOEAIExtractor struct {
	called bool
	res    models.ParsedBOEDocument
	err    error
}

func (m *mockBOEAIExtractor) ExtractBOECalculation(rawText string, imageDataURLs []string) (models.ParsedBOEDocument, error) {
	m.called = true
	return m.res, m.err
}

func TestParseICEGATEBOEText_MultiInvoiceKRWAndUSD(t *testing.T) {
	sampleText := `
INDIAN CUSTOMS
PORT :
BILL OF ENTRY FOR HOME CONSUMPTION
INMAA1 4858782 04/11/2026 H
OOC COPY
PART - I - BILL OF ENTRY SUMMARY
1.BE STATUS 2.MODE
OOC COPY Sea
1.BCD 2.ACD 3.SWS 4.NCCD 5.ADD 6.CVD 7.IGST 8.G.CESS 18.TOT.ASS VAL
357251.3 0 35725.2 0 1356840 0 7145025
9.SG 10.SAED 11.GSIA 12.TTA 13.HEALTH 14.TOTAL DUTY 15.INT 16.PNLTY 17.FINE 19.TOT. AMOUNT
1749816 4315 0 0 1754131
1.SR NO 2.CHALLAN NO 3.PAID ON 4.AMOUNT(Rs.)
1 2064086969 11/11/2026 1749816
1.S.NO 2.INVOICE NO 3.INV. AMT 4.CUR
1 KWC-261014-001 50518800 KRW
2 KWC-261014-002 27420 USD
100 KRW=7.25INR
1 USD=95.9INR
OOC NO. 2074483711
OOC DATE 11-11-2026

PART - II - INVOICE & VALUATION DETAILS (Invoice 1 2 )
1.S.NO 2.INVOICE NO. & DT.
1 KWC-261014-001 14-OCT-26
1.INV VALUE 2.FREIGHT 3.INSURANCE 4.HSS. 5.LOADING 6.COMMN 7.PAY TERMS 8.VALUATION METHOD
50518800 314197 .015% OTH Rule 4 - Transaction Value
14.Cur KRW 9.RELTD No
15.Term FOB
13.MISC CHARGE 14.ASS. VALUE
166142 4143526.31
1 87089900 ACOUSTIC ASSY- AIR ( BA K1.0)INDIA-53130471 2678.000000 2520.000000 PCS 6748560.00
2 87089900 ACOUSTIC ASSY- AIR (AI3 K1.0/1.2)-548143 3576.000000 12240.000000 PCS 43770240.00

PART - II - INVOICE & VALUATION DETAILS (Invoice 2 2 )
1.S.NO 2.INVOICE NO. & DT.
2 KWC-261014-002 14-OCT-26
1.INV VALUE 2.FREIGHT 3.INSURANCE 4.HSS. 5.LOADING 6.COMMN 7.PAY TERMS 8.VALUATION METHOD
27420 288443 .015% OTH Rule 4 - Transaction Value
14.Cur USD 9.RELTD No
15.Term FOB
13.MISC CHARGE 14.ASS. VALUE
83071 3001498.9
1 87089900 HOSE AIR INTAKE-28138-GB500-R2.2(40193750) 5.820000 1000.000000 PCS 5820.00
2 87089900 HOSE AIR INTAKE-28138-GB100- G1.6(40189050) 9.000000 2400.000000 PCS 21600.00

PART - III - DUTIES
1.INVSNO 2.ITEMSN 3.CTH 4.CETH 5.ITEM DESCRIPTION
1 1 87089900 NOEXCISE ACOUSTIC ASSY- AIR ( BA K1.0)INDIA-53130471 N N N N
11.UPI 12.COO 13.C.QTY 14.C.UQC 15.S.QTY 16.S.UQC
2678 KR 2520 PCS 307.44 KGS S N N GNX200
29.ASSESS VALUE 30. TOTAL DUTY
553513.46 135555.5
Notn No. 152/2009 009/2025 001/2017
Notn SNo. 896 II544 56
Rate 5 10 18 0 0
Amount 27675.7 2767.6 105112.2 0 0
Duty Fg 71846 0 0

1.INVSNO 2.ITEMSN 3.CTH 4.CETH 5.ITEM DESCRIPTION
1 2 87089900 NOEXCISE ACOUSTIC ASSY- AIR (AI3 K1.0/1.2)-548143 N N N N
11.UPI 12.COO 13.C.QTY 14.C.UQC 15.S.QTY 16.S.UQC
3576 KR 12240 PCS 1836 KGS S N N GNX200
29.ASSESS VALUE 30. TOTAL DUTY
3590012.85 879194.1
Notn No. 152/2009 009/2025 001/2017
Notn SNo. 896 II544 56
Rate 5 10 18 0 0
Amount 179500.6 17950.1 681743.4 0 0
Duty Fg 465983.7 0 0

1.INVSNO 2.ITEMSN 3.CTH 4.CETH 5.ITEM DESCRIPTION
2 1 87089900 NOEXCISE HOSE AIR INTAKE-28138-GB500-R2.2(40193750) N N N N
11.UPI 12.COO 13.C.QTY 14.C.UQC 15.S.QTY 16.S.UQC
5.82 KR 1000 PCS 300 KGS S N N GNX200
29.ASSESS VALUE 30. TOTAL DUTY
637079.64 156020.8
Notn No. 152/2009 009/2025 001/2017
Notn SNo. 896 II544 56
Rate 5 10 18 0 0
Amount 31854 3185.4 120981.4 0 0
Duty Fg 82692.9 0 0

1.INVSNO 2.ITEMSN 3.CTH 4.CETH 5.ITEM DESCRIPTION
2 2 87089900 NOEXCISE HOSE AIR INTAKE-28138-GB100- G1.6(40189050) N N N N
11.UPI 12.COO 13.C.QTY 14.C.UQC 15.S.QTY 16.S.UQC
9 KR 2400 PCS 1680 KGS S N N GNX200
29.ASSESS VALUE 30. TOTAL DUTY
2364419.26 579046.3
Notn No. 152/2009 009/2025 001/2017
Notn SNo. 896 II544 56
Rate 5 10 18 0 0
Amount 118221 11822.1 449003.2 0 0
Duty Fg 306901.6 0 0

PART - IV - ADDITIONAL DETAILS
1 1 ORC COO KR K032-26-0623402|021120
2 1 ORC COO KR K032-26-0623402|021120
1 1 86100 MANTHRASHIPPING 2026110200102102 KOREA 02-NOV-25
`

	doc := boe_entry.ParseICEGATEBOEText(sampleText)
	if doc.BeNumber != "4858782" || doc.BeDate != "2026-11-04" || doc.Location != "INMAA1" {
		t.Fatalf("unexpected header: %+v", doc)
	}
	if doc.OocDate != "2026-11-11" {
		t.Fatalf("expected OocDate 2026-11-11, got %q", doc.OocDate)
	}
	if doc.ChallanNumber != "2064086969" || doc.PaymentDate != "2026-11-11" || doc.DutyPaid != 1754131 {
		t.Fatalf("unexpected payment/challan (DutyPaid should reconcile to 19.TOT. AMOUNT): %+v", doc)
	}
	if doc.TotalAssessableValue != 7145025 || doc.TotalDuty != 1749816 || doc.InterestINR != 4315 || doc.TotalAmountINR != 1754131 {
		t.Fatalf("unexpected duty totals: %+v", doc)
	}
	if math.Abs(doc.ExchangeRates["KRW"]-0.0725) > 1e-6 || math.Abs(doc.ExchangeRates["USD"]-95.9) > 1e-6 {
		t.Fatalf("unexpected exchange rates: %+v", doc.ExchangeRates)
	}
	if len(doc.Invoices) != 2 {
		t.Fatalf("expected 2 invoice sections, got %d", len(doc.Invoices))
	}

	inv1 := doc.Invoices[0]
	if inv1.InvoiceNumber != "KWC-261014-001" || inv1.Currency != "KRW" || inv1.Incoterm != "FOB" {
		t.Fatalf("unexpected inv1 header: %+v", inv1)
	}
	if inv1.InvoiceValue != 50518800 || inv1.FreightCostINR != 314197 || inv1.MiscChargesINR != 166142 || inv1.InsuranceRate != 0.015 {
		t.Fatalf("unexpected inv1 valuation: %+v", inv1)
	}
	if math.Abs(inv1.ExchangeRate-0.0725) > 1e-6 {
		t.Fatalf("expected inv1 rate 0.0725, got %v", inv1.ExchangeRate)
	}
	if inv1.CertificateOfOriginNo != "K032-26-0623402" || inv1.CertificateOfOriginDate != "2025-11-02" {
		t.Fatalf("unexpected inv1 COO: %+v", inv1)
	}
	if len(inv1.Items) != 2 || inv1.Items[0].PartNumber != "53130471" || inv1.Items[0].CalculationMethod != "CEPA" || inv1.Items[0].BCDRate != 5 || inv1.Items[0].IGSTRate != 18 {
		t.Fatalf("unexpected inv1 items: %+v", inv1.Items)
	}

	inv2 := doc.Invoices[1]
	if inv2.InvoiceNumber != "KWC-261014-002" || inv2.Currency != "USD" || inv2.FreightCostINR != 288443 || inv2.MiscChargesINR != 83071 {
		t.Fatalf("unexpected inv2 valuation: %+v", inv2)
	}
	if len(inv2.Items) != 2 || inv2.Items[0].PartNumber != "40193750" || inv2.Items[1].PartNumber != "40189050" {
		t.Fatalf("unexpected inv2 items: %+v", inv2.Items)
	}
}

func TestParseBOEDocument_FallsBackToAIForScannedPDF(t *testing.T) {
	svc := boe_entry.NewService(nil, nil, nil)
	mockAI := &mockBOEAIExtractor{
		res: models.ParsedBOEDocument{
			BeNumber: "9911223",
			BeDate:   "2026-11-10",
			Location: "INMAA4",
			Source:   "ai_fallback",
			Invoices: []models.ParsedBOEInvoiceSection{
				{
					InvoiceSrNo:   1,
					InvoiceNumber: "INV-SCAN-1",
					Currency:      "USD",
					ExchangeRate:  85.5,
					Items: []models.ParsedBOEItem{
						{ItemSrNo: 1, PartNumber: "P-100", BCDRate: 7.5, SWSRate: 10, IGSTRate: 18, CalculationMethod: "Standard"},
					},
				},
			},
		},
	}
	svc.SetAIExtractor(mockAI)

	doc, err := svc.ParseBOEDocument("", []string{"data:image/jpeg;base64,/9j/4AAQ"})
	if err != nil {
		t.Fatalf("ParseBOEDocument AI fallback failed: %v", err)
	}
	if !mockAI.called {
		t.Fatalf("expected AI fallback extractor to be called for empty text + image")
	}
	if doc.BeNumber != "9911223" || doc.Source != "ai_fallback" || len(doc.Invoices) != 1 {
		t.Fatalf("unexpected AI fallback result: %+v", doc)
	}
}

func TestParseICEGATEBOEText_MidDescriptionPartNumberAndCAIDCDutyFg(t *testing.T) {
	sampleText := `
INMAA4 5544332 01/12/2026 H
PART - I - BILL OF ENTRY SUMMARY
1 USD=95.35INR
1.S.NO 2.INVOICE NO 3.INV. AMT 4.CUR
1 INV-ACT-001 197121.60 USD

PART - II - INVOICE & VALUATION DETAILS (Invoice 1 1 )
1.S.NO 2.INVOICE NO. & DT.
1 INV-ACT-001 25-NOV-26
1.INV VALUE 2.FREIGHT 3.INSURANCE
197121.60 0 0%
14.Cur USD
15.Term CIF

PART - III - DUTIES
1.INVSNO 2.ITEMSN 3.CTH 4.CETH 5.ITEM DESCRIPTION 6.FS 7.PQ 8.DC 9.WC 10.AQ
1 1 84819090 NOEXCISE ACTUATOR ASSY CCV KAPPA EU7 56132711(PART OF N N N N N
ACTUATOR VALVE)
11.UPI 12.COO 13.C.QTY 14.C.UQC 15.S.QTY 16.S.UQC 17.SCH 18.STND/PR 19.RSP 20.REIMP 21.PROV 22.END USE
15.21 KR 12960 PCS 2423.52 KGS S N N GNX200
23.PRODN 24.CNTRL 25.QUALFR 26.CONTNT 27.STMNT 28.SUP DOCS 29.ASSESS VALUE 30. TOTAL DUTY
N N Y N N N 18795544.56 5212944.3
DUTY 1. BCD 2.CVD_05 3.SWS 4.SAD 5.IGST 6.G. CESS 7.ADD 8.CVD 9.SG 10.T.VALUE
Notn No. 009/2025 001/2017
Notn SNo. II466 56
Rate 7.5 10 18 0 0
Amount 1409665.8 140966.6 3662311.9 0 0
Duty Fg 0 0
C. OTHER DUTIES 1.SP EXD 2.CHCESS 3.TTA 4.CESS 5.CAIDC 6.EAIDC 7.CUS EDC 8.CUS HEC 9.NCD 10.AGGR
Notn No. 011/2021
Notn SNo. 17
Rate 0 0 0
Amount 0 0 0
Duty Fg 1409665.84 0
`
	doc := boe_entry.ParseICEGATEBOEText(sampleText)
	if len(doc.Invoices) != 1 || len(doc.Invoices[0].Items) != 1 {
		t.Fatalf("expected 1 invoice with 1 item, got %+v", doc.Invoices)
	}
	it := doc.Invoices[0].Items[0]
	if it.PartNumber != "56132711" {
		t.Fatalf("expected extracted PartNumber 56132711, got %q (desc=%q)", it.PartNumber, it.Description)
	}
	if it.CalculationMethod != "Standard" {
		t.Fatalf("expected CalculationMethod Standard (CAIDC Duty Fg must not trigger CEPA), got %q", it.CalculationMethod)
	}
	if it.BCDRate != 7.5 || it.SWSRate != 10 || it.IGSTRate != 18 {
		t.Fatalf("expected rates 7.5/10/18, got %v/%v/%v", it.BCDRate, it.SWSRate, it.IGSTRate)
	}
	if it.AssessableValueINR != 18795544.56 || it.TotalDutyINR != 5212944.3 {
		t.Fatalf("expected assessable 18795544.56 & duty 5212944.3, got %v & %v", it.AssessableValueINR, it.TotalDutyINR)
	}
}

func TestParseICEGATEBOEText_DutyPaidReconcilesToTotalAmountIncludingInterest(t *testing.T) {
	sampleText := `
INMAA1 5155549 19/11/2026 H
OOC COPY
PART - I - BILL OF ENTRY SUMMARY
1.BCD 2.ACD 3.SWS 4.NCCD 5.ADD 6.CVD 7.IGST 8.G.CESS 18.TOT.ASS VAL
2101363.4 0 210136.2 0 0 5227539 0 26730381
9.SG 10.SAED 11.GSIA 12.TTA 13.HEALTH 14.TOTAL DUTY 15.INT 16.PNLTY 17.FINE 19.TOT. AMOUNT
7539038 6196 0 0 7545234
1.SR NO 2.CHALLAN NO 3.PAID ON 4.AMOUNT(Rs.)
1 2064339725 23/11/2026 7539038
1 USD=95.35INR
`
	doc := boe_entry.ParseICEGATEBOEText(sampleText)
	if doc.TotalDuty != 7539038 {
		t.Fatalf("expected TotalDuty 7539038, got %.0f", doc.TotalDuty)
	}
	if doc.InterestINR != 6196 {
		t.Fatalf("expected InterestINR 6196, got %.0f", doc.InterestINR)
	}
	if doc.TotalAmountINR != 7545234 {
		t.Fatalf("expected TotalAmountINR 7545234, got %.0f", doc.TotalAmountINR)
	}
	if doc.DutyPaid != 7545234 {
		t.Fatalf("expected DutyPaid reconciled to 19.TOT. AMOUNT 7545234, got %.0f", doc.DutyPaid)
	}
}

func TestParseICEGATEBOEText_AirModeInterestPenaltyAndFine(t *testing.T) {
	sampleText := `
INMAA4 4955840 08/11/2026 H
OOC COPY Air T N N N N N F
PART - I - BILL OF ENTRY SUMMARY
1.BCD 2.ACD 3.SWS 4.NCCD 5.ADD 6.CVD 7.IGST 8.G.CESS 18.TOT.ASS VAL
7276 0 727.6 0 0 10172 0 48507
9.SG 10.SAED 11.GSIA 12.TTA 13.HEALTH 14.TOTAL DUTY 15.INT 16.PNLTY 17.FINE 19.TOT. AMOUNT
18176 22 0 5000 23198
1.SR NO 2.CHALLAN NO 3.PAID ON 4.AMOUNT(Rs.)
1 2064112233 09/11/2026 18176
`
	doc := boe_entry.ParseICEGATEBOEText(sampleText)
	if doc.ShipmentMode != "Air" {
		t.Fatalf("expected ShipmentMode Air, got %q", doc.ShipmentMode)
	}
	if doc.TotalDuty != 18176 || doc.InterestINR != 22 || doc.PenaltyINR != 0 || doc.FineINR != 5000 || doc.TotalAmountINR != 23198 {
		t.Fatalf("unexpected duty/int/penalty/fine breakdown: %+v", doc)
	}
	if doc.DutyPaid != 23198 {
		t.Fatalf("expected DutyPaid reconciled to 19.TOT. AMOUNT 23198, got %.0f", doc.DutyPaid)
	}
}
