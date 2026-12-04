import ExcelJS from 'exceljs';
import { describe, expect, it } from 'vitest';
import { extractStructuredCsv, extractStructuredXlsx } from './excel-extractor';

describe('excel-extractor', () => {
  it('extracts side-by-side Commercial Invoice + Packing List, splits panels, fixes float noise, ignores Korean BOM table, and detects USD & all 18 lines', async () => {
    const wb = new ExcelJS.Workbook();
    const ws = wb.addWorksheet('Invoice');

    // Replicate real INZI Controls Excel layout (Commercial Invoice cols 2..11, Packing List cols 12..32)
    ws.getCell('B3').value = 'COMMERCIAL INVOICE';
    ws.mergeCells('B3:K3');
    ws.getCell('L3').value = 'PACKING LIST';
    ws.mergeCells('L3:AF3');

    ws.getCell('J4').value = 'MODE:';
    ws.getCell('K4').value = 'OCEAN';
    ws.getCell('B5').value = '① SHIPPER / EXPORTER';
    ws.getCell('F5').value = '⑧ INVOICE NO.';
    ws.getCell('J5').value = '⑨ DATE';
    ws.getCell('B6').value = 'INZI CONTROLS CO., LTD.';
    ws.getCell('F6').value = 'ICK-ICI260915_SEA';
    ws.getCell('J6').value = new Date('2026-09-15T00:00:00Z');

    ws.getCell('B12').value = '② SHIP TO';
    ws.getCell('F12').value = '⑪ TERMS OF DELIVERY';
    ws.getCell('B13').value = 'INZI CONTROLS INDIA LTD.';
    ws.getCell('F13').value = 'CIF INZI CONTROLS INDIA LTD.';

    ws.getCell('K19').value = '(LCL)';
    ws.getCell('B22').value = '⑥ CARRIER';
    ws.getCell('F22').value = '⑦ SAILING ON OR ABOUT';
    ws.getCell('B23').value = 'HMM PRESTIGE';
    ws.getCell('F23').value = new Date('2026-09-19T00:00:00Z');

    // 2-row merged table headers (row 24-25)
    const invHeader1 = [
      'NO.',
      'DESCRIPTION OF GOODS',
      'CUSTOMER',
      'INZI',
      'Origin',
      'HS CODE',
      'QTY',
      'UNIT',
      'UNIT PRICE',
      'AMOUNT',
    ];
    const invHeader2 = ['', '', 'PART NO.', 'PART NO.', '', '', '', '', 'USD', 'USD'];
    invHeader1.forEach((h, i) => {
      ws.getCell(24, 2 + i).value = h;
    });
    invHeader2.forEach((h, i) => {
      if (h) ws.getCell(25, 2 + i).value = h;
    });

    const plHeader1 = [
      'NO.',
      'DESCRIPTION OF GOODS',
      'CUSTOMER',
      'PART NO.',
      'PROD.',
      '',
      'PLT',
      'N.W(KG)',
      'G.W(KG)',
      'DIMENSION (MM)',
    ];
    const plHeader2 = ['', '', 'PART NO.', '(INZI PN.)', 'QTY', 'UNIT', '', '', '', 'W'];
    plHeader1.forEach((h, i) => {
      if (h) ws.getCell(24, 12 + i).value = h;
    });
    plHeader2.forEach((h, i) => {
      if (h) ws.getCell(25, 12 + i).value = h;
    });

    const items = [
      [1, 'ACTUATOR ASSY(CCV; KAPPA EU7)', '561327', '56132711', 'KR', '8501.10-1000', 3240, 'PCS', 15.21, 49280.4, 605.88, 848.88],
      [2, "BALL VALVE ASS'Y_EU7", '562773', '56277372', 'KR', '8481.90-0000', 3600, 'PCS', 2.48, 8928, 423.468, 498.468],
      [3, 'Gasket : TMM Housing(kappa MV)', '504908', '50490871', 'KR', '4016.93-0000', 3200, 'PCS', 0.46, 1472, 9.120000000000001, 11.120000000000001],
      [4, 'SHAFT SEAL(THETA-3 CCV)', '556817', '55681771', 'KR', '4016.93-0000', 6000, 'PCS', 0.17, 1020.0000000000001, 11.28, 12.78],
      [18, 'ELC 809', '562773', '54588773', 'KR', '3403.99-9000', 18.14, 'KG', 116.2106, 2108.060284, 18.14, 19.64],
    ];

    items.forEach((it, idx) => {
      const r = 26 + idx;
      for (let c = 0; c < 10; c++) {
        ws.getCell(r, 2 + c).value = it[c];
      }
      // Packing list side
      ws.getCell(r, 12).value = it[0];
      ws.getCell(r, 13).value = it[1];
      ws.getCell(r, 14).value = it[2];
      ws.getCell(r, 15).value = it[3];
      ws.getCell(r, 16).value = it[6];
      ws.getCell(r, 17).value = it[7];
      ws.getCell(r, 18).value = 1;
      ws.getCell(r, 19).value = it[10];
      ws.getCell(r, 20).value = it[11];
    });

    // Sub total row with IEEE-754 float noise
    const subRow = 26 + items.length;
    ws.getCell(subRow, 2).value = 'SUB TOTAL';
    ws.getCell(subRow, 8).value = 89240;
    ws.getCell(subRow, 9).value = 'PCS';
    ws.getCell(subRow, 11).value = 73662.460284;
    ws.getCell(subRow, 12).value = 'SUB TOTAL';
    ws.getCell(subRow, 18).value = 7;
    ws.getCell(subRow, 19).value = 1321.9979999999998;
    ws.getCell(subRow, 20).value = 1674.9979999999998;

    // Multi-unit KG subtotal continuation row
    ws.getCell(subRow + 1, 8).value = 18.14;
    ws.getCell(subRow + 1, 9).value = 'KG';

    // Trailing vessel/voyage schedule mini-table + Korean BOM table
    const schedRow = subRow + 5;
    ws.getCell(schedRow, 7).value = 'VESSEL NAME';
    ws.getCell(schedRow, 8).value = 'VOY NO';
    ws.getCell(schedRow, 11).value = 'BUSAN';
    ws.getCell(schedRow, 12).value = 'KATTUPALLI(=CHENNAI)';
    ws.getCell(schedRow + 1, 7).value = 'HMM PRESTIGE';
    ws.getCell(schedRow + 1, 8).value = '0120W';
    ws.getCell(schedRow + 1, 11).value = '2026-09-19';
    ws.getCell(schedRow + 1, 12).value = '2026-10-06';

    // Hidden calculation sheet that must be ignored
    const hiddenWs = wb.addWorksheet('Costing_Hidden', { state: 'hidden' });
    hiddenWs.getCell('A1').value = 'CURRENCY';
    hiddenWs.getCell('B1').value = 'KRW';
    hiddenWs.getCell('A2').value = 'TOTAL';
    hiddenWs.getCell('B2').value = 99999999;

    const buffer = await wb.xlsx.writeBuffer();
    const res = await extractStructuredXlsx(new Uint8Array(buffer as ArrayBuffer));

    expect(res.summary.supplierName).toBe('INZI CONTROLS CO., LTD.');
    expect(res.summary.invoiceNumber).toBe('ICK-ICI260915_SEA');
    expect(res.summary.invoiceDate).toBe('2026-09-15');
    expect(res.summary.currency).toBe('USD');
    expect(res.summary.incoterm).toBe('CIF');
    expect(res.summary.shipmentMode).toBe('Sea');
    expect(res.summary.shipmentType).toBe('LCL');
    expect(res.summary.totalValue).toBe(73662.46);
    expect(res.summary.grossWeightKg).toBe(1674.998);
    expect(res.summary.vesselName).toBe('HMM PRESTIGE / 0120W');
    expect(res.summary.etd).toBe('2026-09-19');
    expect(res.summary.eta).toBe('2026-10-06');

    expect(res.summary.lines).toHaveLength(5);
    expect(res.summary.lines[0]).toMatchObject({
      partNumber: '56132711',
      alternatePartNumber: '561327',
      description: 'ACTUATOR ASSY(CCV; KAPPA EU7)',
      unit: 'PCS',
      quantity: 3240,
      unitPrice: 15.21,
      amount: 49280.4,
    });
    expect(res.summary.lines[3]).toMatchObject({
      partNumber: '55681771',
      quantity: 6000,
      unitPrice: 0.17,
      amount: 1020,
    });
    expect(res.summary.lines[4]).toMatchObject({
      partNumber: '54588773',
      alternatePartNumber: '562773',
      unit: 'KG',
      quantity: 18.14,
      unitPrice: 116.2106,
    });

    // Clean Markdown & no hidden sheet / float noise
    expect(res.formattedText).toContain('[Workbook Summary (Extracted)]');
    expect(res.formattedText).toContain('Currency: USD');
    expect(res.formattedText).not.toContain('Costing_Hidden');
    expect(res.formattedText).not.toContain('1020.0000000000001');
    expect(res.formattedText).not.toContain('1674.9979999999998');
  });

  it('evaluates uncached formulas, detects currency from numFmt, skips hidden rows/cols, and handles item named TOTAL', async () => {
    const wb = new ExcelJS.Workbook();
    const ws = wb.addWorksheet('Commercial Invoice');

    ws.getCell('A1').value = 'Exporter:';
    ws.getCell('B1').value = 'Bosch GmbH';
    ws.getCell('A2').value = 'Invoice No:';
    ws.getCell('B2').value = 'INV-900';
    ws.getCell('A3').value = 'Invoice Date:';
    ws.getCell('B3').value = '15-Sep-2026';

    ws.getRow(5).values = ['Part No', 'Description', 'Qty', 'Unit', 'Unit Price', 'Amount'];
    ws.getRow(6).values = ['PN-10', 'TOTAL CONTROL VALVE', 10, 'PCS', 25.5, { formula: 'C6*E6' }];
    ws.getCell('E6').numFmt = '€#,##0.00';
    ws.getCell('F6').numFmt = '€#,##0.00';

    // Hidden row that must be ignored
    ws.getRow(7).values = ['PN-HIDDEN', 'Secret row', 99, 'PCS', 100, 9900];
    ws.getRow(7).hidden = true;

    ws.getRow(8).values = ['PN-20', 'Relay Switch', 4, 'NOS', 12.5, { formula: 'C8*E8' }];
    ws.getRow(9).values = ['', 'Grand Total', '', '', '', { formula: 'SUM(F6:F8)' }];

    const buffer = await wb.xlsx.writeBuffer();
    const res = await extractStructuredXlsx(new Uint8Array(buffer as ArrayBuffer));

    expect(res.summary.supplierName).toBe('Bosch GmbH');
    expect(res.summary.invoiceNumber).toBe('INV-900');
    expect(res.summary.invoiceDate).toBe('2026-09-15');
    expect(res.summary.currency).toBe('EUR');
    expect(res.summary.lines).toHaveLength(2);
    expect(res.summary.lines[0]).toMatchObject({
      partNumber: 'PN-10',
      description: 'TOTAL CONTROL VALVE',
      quantity: 10,
      unitPrice: 25.5,
      amount: 255,
    });
    expect(res.summary.lines[1]).toMatchObject({
      partNumber: 'PN-20',
      quantity: 4,
      unitPrice: 12.5,
      amount: 50,
    });
    expect(res.summary.totalValue).toBe(305);
  });

  it('extracts multi-sheet workbooks prioritizing Invoice sheet and merging Packing List weight + containers', async () => {
    const wb = new ExcelJS.Workbook();
    const pl = wb.addWorksheet('Packing List');
    pl.getRow(1).values = ['Part No', 'Description', 'Qty', 'N.W(KG)', 'G.W(KG)', 'Container'];
    pl.getRow(2).values = ['A-1', 'Sensor', 100, 45, 52.5, 'MSCU1234567 40HC'];
    pl.getRow(3).values = ['Total', '', 100, 45, 52.5, ''];

    const inv = wb.addWorksheet('Commercial Invoice');
    inv.getRow(1).values = ['Supplier', 'Acme Corp'];
    inv.getRow(2).values = ['Invoice No', 'AC-2026-1'];
    inv.getRow(4).values = ['Part No', 'Description', 'UOM', 'Qty', 'Unit Price (USD)', 'Total (USD)'];
    inv.getRow(5).values = ['A-1', 'Sensor', 'PCS', 100, 12.5, 1250];

    const buffer = await wb.xlsx.writeBuffer();
    const res = await extractStructuredXlsx(new Uint8Array(buffer as ArrayBuffer));

    expect(res.summary.invoiceNumber).toBe('AC-2026-1');
    expect(res.summary.currency).toBe('USD');
    expect(res.summary.totalValue).toBe(1250);
    expect(res.summary.grossWeightKg).toBe(52.5);
    expect(res.summary.containers).toEqual([{ containerNumber: 'MSCU1234567', containerSizeType: '40FT_HC' }]);
    expect(res.summary.lines).toHaveLength(1);
    // Invoice sheet prioritized before Packing List sheet
    expect(res.formattedText.indexOf('[Sheet: Commercial Invoice]')).toBeLessThan(
      res.formattedText.indexOf('[Sheet: Packing List]'),
    );
  });

  it('extracts structured CSV invoices cleanly', () => {
    const csv = [
      'Invoice No,INV-CSV-77',
      'Currency,USD',
      'Part No,Description,Unit,Qty,Unit Price,Amount',
      'P-100,Valve Body,PCS,50,14.20,710.00',
      'Total,,,, ,710.00',
    ].join('\n');

    const res = extractStructuredCsv(csv);
    expect(res.summary.invoiceNumber).toBe('INV-CSV-77');
    expect(res.summary.currency).toBe('USD');
    expect(res.summary.totalValue).toBe(710);
    expect(res.summary.lines).toHaveLength(1);
    expect(res.summary.lines[0]).toMatchObject({
      partNumber: 'P-100',
      quantity: 50,
      unitPrice: 14.2,
      amount: 710,
    });
  });

  it('extracts all 18 lines, USD, 73662.46, and ignores Korean BOM table on full real-world CSV dump', () => {
    const fullCsv = `,,,,,,,,,,,,,,,,,,,,,,,,,,,,,,,
,,,,,,,,,,,,,,,,,,,,,,,,,,,,,,,
,COMMERCIAL INVOICE,,,,,,,,,,PACKING LIST,,,,,,,,,,,,,,,,,,,,
,,,,,,,,,MODE:,OCEAN,,,,,,,,,,,,MODE:,OCEAN,,,,,,,,
,① SHIPPER / EXPORTER,,,,⑧ INVOICE NO.,,,,⑨ DATE,,① SHIPPER / EXPORTER,,,,⑧ INVOICE NO.,,,,,,,,,,,,,,,,
,"INZI CONTROLS CO., LTD.",,,,ICK-ICI260915_SEA,,,,2026-09-15,,"INZI CONTROLS CO., LTD.",,,,ICK-ICI260915_SEA,,,,,,,,,,,,,,,,
,② SHIP TO,,,,⑪ TERMS OF DELIVERY,,,,,,② SHIP TO,,,,⑪ TERMS OF DELIVERY,,,,,,,,,,,,,,,,
,INZI CONTROLS INDIA LTD.,,,,CIF INZI CONTROLS INDIA LTD.,,,,,,INZI CONTROLS INDIA LTD.,,,,CIF INZI CONTROLS INDIA LTD.,,,,,,,,,,,,,,,,
,,,,,,,,,,(LCL),,,,,,,,,,,,,,,,,,,,,
,⑥ CARRIER,,,,⑦ SAILING ON OR ABOUT,,,,,,⑥ CARRIER,,,,⑦SAILING ON OR ABOUT,,,,,,,,,,,,,,,,
,HMM PRESTIGE,,,,2026-09-19,,,,,,,,,,2026-09-19,,,,,,,,,,,,,,,,
,NO.,DESCRIPTION OF GOODS,CUSTOMER,INZI,Origin,HS CODE,QTY,UNIT,UNIT PRICE,AMOUNT,NO.,DESCRIPTION OF GOODS,CUSTOMER,PART NO.,PROD.,,PLT,,,DIMENSION (MM),,,,,,,,,,,
,,,PART NO.,PART NO.,,,,,USD,USD,,,PART NO.,(INZI PN.),QTY,UNIT,PLT,N.W(KG),G.W(KG),W,,L,,H,cbm,C.W,,,,,
,1,ACTUATOR ASSY(CCV; KAPPA EU7),561327,56132711,KR,8501.10-1000,3240,PCS,15.21,49280.4,1,ACTUATOR ASSY(CCV; KAPPA EU7),561327,56132711,3240,PCS,3,605.88,848.88,1140,X,1140,X,870,3.391956,566.456652,60,54,60,54,제온테크
,2,BALL VALVE ASS'Y_EU7,562773,56277372,KR,8481.90-0000,3600,PCS,2.48,8928,2,BALL VALVE ASS'Y_EU7,562773,56277372,3600,PCS,3,423.468,498.468,1100,X,1100,X,1120,4.0656,678.9552,50,72,50,72,한빛
,3,Gasket : TMM Housing(kappa MV),504908,50490871,KR,4016.93-0000,3200,PCS,0.46,1472,3,Gasket : TMM Housing(kappa MV),504908,50490871,3200,PCS,1,9.120000000000001,11.120000000000001,1100,X,1100,X,1100,1.331,222.277,1600,2,1600,2,(주)진양오일씰
,4,SHAFT SEAL(THETA-3 CCV),556817,55681771,KR,4016.93-0000,6000,PCS,0.17,1020.0000000000001,4,SHAFT SEAL(THETA-3 CCV),556817,55681771,6000,PCS,1,11.28,12.78,,,,,,0,0,6000,1,6000,1,(주)진양오일씰
,5,VALVE SEAT EGR(kappa MV),540188,54018872,KR,3926.90-9000,5000,PCS,0.48,2400,5,VALVE SEAT EGR(kappa MV),540188,54018872,5000,PCS,1,25,26.5,,,,,,0,0,5000,1,5000,1,후성정공(주)
,6,VALVE SEAT HTR(kappa MV),540187,54018772,KR,3926.90-9000,3000,PCS,0.42,1260,6,VALVE SEAT HTR(kappa MV),540187,54018772,3000,PCS,1,15,16.5,,,,,,0,0,3000,1,3000,1,후성정공(주)
,7,VALVE SEAT RAD(kappa MV),540185,54018572,KR,3926.90-9000,3000,PCS,0.61,1830,7,VALVE SEAT RAD(kappa MV),540185,54018572,3000,PCS,1,15,17.5,,,,,,0,0,1000,3,1000,3,후성정공(주)
,8,WAVE SPRING - EGR(kappa MV),549700,54970072,KR,7320.20-9000,3000,PCS,0.11,330,8,WAVE SPRING - EGR(kappa MV),549700,54970072,3000,PCS,1,5.1,7.6,,,,,,0,0,1000,3,1000,3,(주)풍산테크윈
,9,WAVE SPRING - HTR(kappa MV),549699,54969972,KR,7320.20-9000,3000,PCS,0.12,360,9,WAVE SPRING - HTR(kappa MV),549699,54969972,3000,PCS,1,9,11.5,,,,,,0,0,1000,3,1000,3,(주)풍산테크윈
,10,WAVE SPRING - RAD(kappa MV),549698,54969872,KR,7320.20-9000,3200,PCS,0.17,544,10,WAVE SPRING - RAD(kappa MV),549698,54969872,3200,PCS,1,14.399999999999999,19.4,,,,,,0,0,400,8,400,8,(주)풍산테크윈
,11,Side Oil Seal EGR(kappa MV),549703,54970372,KR,8487.90-9010,4000,PCS,0.17,680,11,Side Oil Seal EGR(kappa MV),549703,54970372,4000,PCS,1,4.1599999999999993,5.6599999999999993,,,,,,0,0,4000,1,4000,1,평화오일씰공업(주)
,12,Side Oil Seal Heater(kappa MV),549702,54970272,KR,8487.90-9010,4000,PCS,0.17,680,12,Side Oil Seal Heater(kappa MV),549702,54970272,4000,PCS,1,6.44,8.4400000000000013,,,,,,0,0,2000,2,2000,2,평화오일씰공업(주)
,13,Side Oil Seal RAD(kappa MV),549701,54970172,KR,8487.90-9010,3000,PCS,0.18,540,13,Side Oil Seal RAD(kappa MV),549701,54970172,3000,PCS,1,10.05,12.05,,,,,,0,0,1500,2,1500,2,평화오일씰공업(주)
,14,INSERT BUSH(M8x13Lx1.6t),540156,54015672,KR,7318.22-0000,3000,PCS,0.03,90,14,INSERT BUSH(M8x13Lx1.6t),540156,54015672,3000,PCS,1,15.360000000000001,16.86,,,,,,0,0,3000,1,3000,1,삼도멀티
,15,SELF TAPPING SCREW-Ø4(kappa MV),551046,55104672,KR,7318.15-1000,15000,PCS,0.06,900,15,SELF TAPPING SCREW-Ø4(kappa MV),551046,55104672,15000,PCS,1,45,47.5,,,,,,0,0,5000,3,5000,3,서울금속
,16,SELF TAPPING SCREW-Ø5(kappa MV),549704,54970473,KR,7318.15-1000,20000,PCS,0.05,1000,16,SELF TAPPING SCREW-Ø5(kappa MV),549704,54970473,20000,PCS,1,62,65,,,,,,0,0,5000,4,5000,4,서울금속
,17,INSERT NUT M8 (Kappa TMS),550242,55024272,KR,7318.16-0000,4000,PCS,0.06,240,17,INSERT NUT M8 (Kappa TMS),550242,55024272,4000,PCS,1,27.599999999999998,29.599999999999998,,,,,,0,0,2000,2,2000,2,한부금속
,18,ELC 809,562773,54588773,KR,3403.99-9000,18.14,KG,116.2106,2108.060284,18,ELC 809,562773,54588773,18.14,KG,1,18.14,19.64,,,,,,0,0,18.14,1,18.14,1,부원실업㈜
,SUB TOTAL,,,,,,89240,PCS,,73662.460284,SUB TOTAL,,,,89240,PCS,7,1321.9979999999998,1674.9979999999998,8.788556,,,,CBM,8.788556,,,,,,
,,,,,,,18.14,KG,,,,,,,18.14,KG,,,,,,,,,,,,,,,
구분,ZFKB 오더번호,창고,금액
ICI,465071,시화창고,73662.460284
,,,,,,VESSEL NAME,VOY NO,D.CLG,C.CLG,BUSAN,KATTUPALLI(=CHENNAI),,
,,,,,,HMM PRESTIGE,0120W,9/15 AM,9/16 AM,2026-09-19,2026-10-06,,
,▣ HMI/KIN/HMI Pune_BI3/QY/QU2i_Kappa PE 1.2 / K TGDI 1.5_CCV 부품 포장사양변경 관련 1차 점검,,,,,,,,,,,,,,,,,,,,,,,,,,,,,,,,,,,,,,,,,,,,,,
,구분,No.,부품 명칭,품번 INZI,변경 품번 INZI,도번,품명,HS CODE,COO,판매단가(USD),소요량,단위,업종,공급방안,공급처,월 소요량,단품 무게,박스 사이즈,,,박스당 적재량,박스당 kg,일 CAPA,PLT 사양,,,,,수출필요 PLT 수량,필요 PLT 제품 수량,40' HQ 필요댓수,40' 필요댓수 운반비,개당 운반비
,KAPPA CCV,1,Actuator Assy,56132711,56132711,561327,ACTUATOR ASSY(CCV; KAPPA EU7),8501.10-1000,KR,15.21,1,EA,,한국 KD,제온테크,18486,0.187,580,370,250,60,11.72,1500,18,1140,1140,870,1080,282.96,18,19440,0.45,1926005.4,99.07`;

    const res = extractStructuredCsv(fullCsv, 'INZI.csv');
    expect(res.summary.supplierName).toBe('INZI CONTROLS CO., LTD.');
    expect(res.summary.invoiceNumber).toBe('ICK-ICI260915_SEA');
    expect(res.summary.invoiceDate).toBe('2026-09-15');
    expect(res.summary.currency).toBe('USD');
    expect(res.summary.totalValue).toBe(73662.46);
    expect(res.summary.grossWeightKg).toBe(1674.998);
    expect(res.summary.vesselName).toBe('HMM PRESTIGE / 0120W');
    expect(res.summary.etd).toBe('2026-09-19');
    expect(res.summary.eta).toBe('2026-10-06');
    expect(res.summary.lines).toHaveLength(18);
    expect(res.summary.lines[0]?.partNumber).toBe('56132711');
    expect(res.summary.lines[17]?.partNumber).toBe('54588773');
    expect(res.summary.lines[17]?.unit).toBe('KG');
    expect(res.formattedText.length).toBeLessThan(5000);
    expect(res.formattedText).not.toContain('1926005.4');
  });

  it('does not duplicate merged slave cells or falsely split wide merged description columns', async () => {
    const wb = new ExcelJS.Workbook();
    const ws = wb.addWorksheet('Commercial Invoice');

    ws.getCell('A1').value = 'SHIPPER';
    ws.mergeCells('A1:B1');
    ws.getCell('C1').value = 'ACME EXPORTS LTD.';
    ws.mergeCells('C1:F1');

    ws.getCell('A2').value = 'INVOICE NO.';
    ws.mergeCells('A2:B2');
    ws.getCell('C2').value = 'ACM-2026-88';
    ws.mergeCells('C2:F2');

    // Merge DESCRIPTION OF GOODS across 4 columns (B4:E4) and data rows too
    ws.getCell('A4').value = 'NO.';
    ws.getCell('B4').value = 'DESCRIPTION OF GOODS';
    ws.mergeCells('B4:E4');
    ws.getCell('F4').value = 'PART NO.';
    ws.getCell('G4').value = 'QTY';
    ws.getCell('H4').value = 'UNIT';
    ws.getCell('I4').value = 'UNIT PRICE (USD)';
    ws.getCell('J4').value = 'AMOUNT (USD)';

    ws.getCell('A5').value = 1;
    ws.getCell('B5').value = 'HYDRAULIC VALVE ASSEMBLY';
    ws.mergeCells('B5:E5');
    ws.getCell('F5').value = 'HV-9001';
    ws.getCell('G5').value = 50;
    ws.getCell('H5').value = 'PCS';
    ws.getCell('I5').value = 22.5;
    ws.getCell('J5').value = 1125;

    ws.getCell('A6').value = 'TOTAL';
    ws.mergeCells('A6:F6');
    ws.getCell('J6').value = 1125;

    const buffer = await wb.xlsx.writeBuffer();
    const res = await extractStructuredXlsx(new Uint8Array(buffer as ArrayBuffer));

    expect(res.summary.supplierName).toBe('ACME EXPORTS LTD.');
    expect(res.summary.invoiceNumber).toBe('ACM-2026-88');
    expect(res.summary.currency).toBe('USD');
    expect(res.summary.totalValue).toBe(1125);
    expect(res.summary.lines).toHaveLength(1);
    expect(res.summary.lines[0]).toMatchObject({
      partNumber: 'HV-9001',
      description: 'HYDRAULIC VALVE ASSEMBLY',
      unit: 'PCS',
      quantity: 50,
      unitPrice: 22.5,
      amount: 1125,
    });
  });

  it('disambiguates merged Goods description sub-columns [SlNo | PartNo | Desc], [Qty | EA], [US$ | Price], and skips G.TOTAL', async () => {
    const wb = new ExcelJS.Workbook();
    const ws = wb.addWorksheet('INVOICE');

    ws.getCell('A1').value = 'Invoice No:';
    ws.getCell('B1').value = 'EXP-2026-009';

    // Exact layout from multi-subcolumn commercial invoice screenshot
    ws.getCell('A3').value = 'Shipping Mark';
    ws.getCell('B3').value = 'Goods description';
    ws.mergeCells('B3:D3');
    ws.getCell('E3').value = 'HS';
    ws.getCell('F3').value = 'Quantity';
    ws.mergeCells('F3:G3');
    ws.getCell('H3').value = 'Unit Price';
    ws.mergeCells('H3:I3');
    ws.getCell('J3').value = 'Amount';
    ws.mergeCells('J3:K3');

    ws.getCell('B4').value = 'SUBSIDIARY MATERIAL FOR AUTOMOBILE PARTS';
    ws.mergeCells('B4:D4');

    ws.getCell('B5').value = 1;
    ws.getCell('C5').value = 'TF375-65000';
    ws.getCell('D5').value = 'CCS HOUSING_PREMIUM';
    ws.getCell('E5').value = '8507.90';
    ws.getCell('F5').value = 3000;
    ws.getCell('G5').value = 'EA';
    ws.getCell('H5').value = 'US$';
    ws.getCell('I5').value = 3.383;
    ws.getCell('J5').value = 'US$';
    ws.getCell('K5').value = 10150.38;

    ws.getCell('B6').value = 2;
    ws.getCell('C6').value = 'TF375-65100';
    ws.getCell('D6').value = 'CCS HOUSING_BASIC';
    ws.getCell('E6').value = '8507.90';
    ws.getCell('F6').value = 600;
    ws.getCell('G6').value = 'EA';
    ws.getCell('H6').value = 'US$';
    ws.getCell('I6').value = 2.632;
    ws.getCell('J6').value = 'US$';
    ws.getCell('K6').value = 1578.95;

    ws.getCell('B7').value = 'G.TOTAL';
    ws.mergeCells('B7:D7');
    ws.getCell('F7').value = 3600;
    ws.getCell('G7').value = 'EA';
    ws.getCell('J7').value = 'US$';
    ws.getCell('K7').value = 11729.32;

    ws.getCell('B8').value = '/////////////////////////////////////////////////////////////////';
    ws.mergeCells('B8:I8');

    const buffer = await wb.xlsx.writeBuffer();
    const res = await extractStructuredXlsx(new Uint8Array(buffer as ArrayBuffer));

    expect(res.summary.currency).toBe('USD');
    expect(res.summary.totalValue).toBe(11729.32);
    expect(res.summary.lines).toHaveLength(2);
    expect(res.summary.lines[0]).toMatchObject({
      partNumber: 'TF375-65000',
      description: 'CCS HOUSING_PREMIUM',
      unit: 'EA',
      quantity: 3000,
      unitPrice: 3.383,
      amount: 10150.38,
    });
    expect(res.summary.lines[1]).toMatchObject({
      partNumber: 'TF375-65100',
      description: 'CCS HOUSING_BASIC',
      unit: 'EA',
      quantity: 600,
      unitPrice: 2.632,
      amount: 1578.95,
    });
  });
});
