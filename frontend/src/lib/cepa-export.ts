import type { CEPASavingsReport } from '@/types/cepa';

function triggerDownload(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  document.body.removeChild(a);
  URL.revokeObjectURL(url);
}

export async function exportCEPASavingsExcel(report: CEPASavingsReport): Promise<void> {
  const { default: ExcelJS } = await import('exceljs');
  const wb = new ExcelJS.Workbook();
  wb.creator = 'Import Manager Next';
  wb.created = new Date();

  const k = report.kpis;
  const summary = wb.addWorksheet('Summary');
  summary.columns = [
    { header: 'Metric', key: 'metric', width: 42 },
    { header: 'Value', key: 'value', width: 24 },
  ];
  summary.addRows([
    { metric: 'Total CEPA Bills of Entry', value: k.totalCepaBoes },
    { metric: 'Total CEPA Line Items', value: k.totalCepaLines },
    { metric: 'CEPA Assessable Value (INR)', value: k.totalAssessableValue },
    { metric: 'Standard Counterfactual BCD (INR)', value: k.standardBcdTotal },
    { metric: 'Standard Counterfactual SWS (INR)', value: k.standardSwsTotal },
    { metric: 'Standard Counterfactual BCD + SWS (INR)', value: k.standardDutyTotal },
    { metric: 'Assessed CEPA BCD (INR)', value: k.cepaBcdTotal },
    { metric: 'Assessed CEPA SWS (INR)', value: k.cepaSwsTotal },
    { metric: 'Assessed CEPA BCD + SWS (INR)', value: k.cepaDutyTotal },
    { metric: 'BCD Savings (INR)', value: k.bcdSavings },
    { metric: 'Cascading SWS Savings (INR)', value: k.swsSavings },
    { metric: 'Total CEPA Savings (BCD + SWS) (INR)', value: k.totalSavings },
    { metric: 'Effective Standard BCD Rate (%)', value: k.effectiveStandardBcdRate },
    { metric: 'Effective CEPA BCD Rate (%)', value: k.effectiveCepaBcdRate },
    { metric: 'COO Compliance (%)', value: k.cooCompliancePercent },
  ]);

  const boeSheet = wb.addWorksheet('BOE Savings Ledger');
  boeSheet.columns = [
    { header: 'BE Number', key: 'beNumber', width: 14 },
    { header: 'BE Date', key: 'beDate', width: 12 },
    { header: 'Port', key: 'location', width: 10 },
    { header: 'Invoice No', key: 'invoiceNumber', width: 18 },
    { header: 'Supplier', key: 'supplierName', width: 26 },
    { header: 'Origin', key: 'countryOfOrigin', width: 14 },
    { header: 'Trade Agreement', key: 'tradeAgreement', width: 34 },
    { header: 'COO Number', key: 'cooNo', width: 20 },
    { header: 'COO Date', key: 'cooDate', width: 12 },
    { header: 'Status', key: 'status', width: 16 },
    { header: 'Assessable (INR)', key: 'assessableValue', width: 18 },
    { header: 'Std BCD+SWS (INR)', key: 'standardTotalDuty', width: 18 },
    { header: 'CEPA BCD+SWS (INR)', key: 'cepaTotalDuty', width: 18 },
    { header: 'BCD Saved (INR)', key: 'bcdSavings', width: 16 },
    { header: 'SWS Saved (INR)', key: 'swsSavings', width: 16 },
    { header: 'Total CEPA Savings (INR)', key: 'totalSavings', width: 22 },
  ];
  for (const r of report.boeRows) {
    boeSheet.addRow({
      beNumber: r.beNumber || 'Pending BE',
      beDate: r.beDate,
      location: r.location,
      invoiceNumber: r.invoiceNumber,
      supplierName: r.supplierName,
      countryOfOrigin: r.countryOfOrigin,
      tradeAgreement: r.tradeAgreement,
      cooNo: r.certificateOfOriginNo || 'MISSING',
      cooDate: r.certificateOfOriginDate || '',
      status: r.status,
      assessableValue: r.assessableValue,
      standardTotalDuty: r.standardTotalDuty,
      cepaTotalDuty: r.cepaTotalDuty,
      bcdSavings: r.bcdSavings,
      swsSavings: r.swsSavings,
      totalSavings: r.totalSavings,
    });
  }

  const partSheet = wb.addWorksheet('Part & HSN Savings');
  partSheet.columns = [
    { header: 'Part Number', key: 'partNumber', width: 18 },
    { header: 'Description', key: 'description', width: 32 },
    { header: 'HSN Code', key: 'hsnCode', width: 14 },
    { header: 'Unit', key: 'unit', width: 8 },
    { header: 'BOEs', key: 'boeCount', width: 8 },
    { header: 'Total Qty', key: 'totalQuantity', width: 12 },
    { header: 'Assessable (INR)', key: 'totalAssessableValue', width: 18 },
    { header: 'Std BCD %', key: 'avgStandardBcdRate', width: 12 },
    { header: 'CEPA BCD %', key: 'avgCepaBcdRate', width: 12 },
    { header: 'BCD Saved (INR)', key: 'bcdSavings', width: 16 },
    { header: 'SWS Saved (INR)', key: 'swsSavings', width: 16 },
    { header: 'Total Savings (BCD+SWS) (INR)', key: 'totalSavings', width: 24 },
    { header: 'Savings / Unit (INR)', key: 'unitSavings', width: 18 },
  ];
  for (const p of report.byPart) {
    partSheet.addRow(p);
  }

  if (report.missedOpportunities.length > 0) {
    const oppSheet = wb.addWorksheet('Missed Opportunities');
    oppSheet.columns = [
      { header: 'BE Number', key: 'beNumber', width: 14 },
      { header: 'BE Date', key: 'beDate', width: 12 },
      { header: 'Invoice No', key: 'invoiceNumber', width: 18 },
      { header: 'Supplier', key: 'supplierName', width: 24 },
      { header: 'Origin Country', key: 'countryOfOrigin', width: 14 },
      { header: 'Part Number', key: 'partNumber', width: 18 },
      { header: 'HSN Code', key: 'hsnCode', width: 14 },
      { header: 'Assessable (INR)', key: 'assessableValue', width: 18 },
      { header: 'Applied BCD %', key: 'appliedBcdRate', width: 14 },
      { header: 'BCD Paid (INR)', key: 'paidBcdAmount', width: 16 },
      { header: 'Suggested Agreement', key: 'suggestedAgreement', width: 34 },
    ];
    for (const opp of report.missedOpportunities) {
      oppSheet.addRow(opp);
    }
  }

  const buf = await wb.xlsx.writeBuffer();
  const blob = new Blob([buf], {
    type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
  });
  triggerDownload(blob, 'CEPA_Savings_Report.xlsx');
}

export async function exportCEPASavingsPdf(
  report: CEPASavingsReport,
  companyHeader?: string,
): Promise<void> {
  const [{ jsPDF }, { default: autoTable }] = await Promise.all([
    import('jspdf'),
    import('jspdf-autotable'),
  ]);
  const doc = new jsPDF({ orientation: 'landscape', unit: 'pt', format: 'a4' });
  const k = report.kpis;
  doc.setFontSize(13);
  const title = companyHeader
    ? `${companyHeader} — CEPA Preferential Duty Savings Report (BCD + SWS)`
    : 'Import Manager Next Generation — CEPA Preferential Duty Savings Report (BCD + SWS)';
  doc.text(title, 32, 34);
  doc.setFontSize(9);
  doc.text(
    `CEPA BOEs: ${k.totalCepaBoes} (${k.totalCepaLines} lines) | BCD Saved: INR ${k.bcdSavings.toFixed(2)} | ` +
      `SWS Saved: INR ${k.swsSavings.toFixed(2)} | Total CEPA Savings (BCD+SWS): INR ${k.totalSavings.toFixed(2)} | ` +
      `COO Compliance: ${k.cooCompliancePercent.toFixed(1)}%`,
    32,
    52,
  );

  autoTable(doc, {
    startY: 66,
    styles: { fontSize: 7.5 },
    head: [[
      'BE No',
      'BE Date',
      'Invoice',
      'Supplier',
      'Origin',
      'Trade Agreement',
      'COO No',
      'Assessable',
      'Std BCD+SWS',
      'CEPA BCD+SWS',
      'BCD Saved',
      'SWS Saved',
      'Total Saved',
    ]],
    body: report.boeRows.map((r) => [
      r.beNumber || 'Pending',
      r.beDate,
      r.invoiceNumber,
      r.supplierName,
      r.countryOfOrigin,
      r.tradeAgreement,
      r.certificateOfOriginNo || 'MISSING',
      r.assessableValue.toFixed(2),
      r.standardTotalDuty.toFixed(2),
      r.cepaTotalDuty.toFixed(2),
      r.bcdSavings.toFixed(2),
      r.swsSavings.toFixed(2),
      r.totalSavings.toFixed(2),
    ]),
  });

  doc.save('CEPA_Savings_Report.pdf');
}
