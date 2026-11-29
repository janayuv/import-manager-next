export interface CEPASavingsFilter {
  startDate: string;
  endDate: string;
  tradeAgreement: string;
  supplierId: string;
  countryOfOrigin: string;
  onlyReconciled: boolean;
  search: string;
}

export interface CEPASavingsKPIs {
  totalCepaBoes: number;
  totalCepaLines: number;
  totalAssessableValue: number;
  standardBcdTotal: number;
  standardSwsTotal: number;
  standardDutyTotal: number;
  cepaBcdTotal: number;
  cepaSwsTotal: number;
  cepaDutyTotal: number;
  bcdSavings: number;
  swsSavings: number;
  totalSavings: number;
  effectiveStandardBcdRate: number;
  effectiveCepaBcdRate: number;
  cooDocumentedBoes: number;
  cooMissingBoes: number;
  cooCompliancePercent: number;
  complianceIssueCount: number;
  missedOpportunityCount: number;
  missedOpportunityValueInr: number;
}

export interface CEPASavingsLineRow {
  boeCalcId: string;
  shipmentId: string;
  beNumber: string;
  beDate: string;
  invoiceNumber: string;
  supplierName: string;
  countryOfOrigin: string;
  tradeAgreement: string;
  itemId: string;
  partNumber: string;
  description: string;
  hsnCode: string;
  unit: string;
  quantity: number;
  assessableValue: number;
  standardBcdRate: number;
  standardSwsRate: number;
  cepaBcdRate: number;
  cepaSwsRate: number;
  standardBcd: number;
  standardSws: number;
  standardTotalDuty: number;
  cepaBcd: number;
  cepaSws: number;
  cepaTotalDuty: number;
  bcdSavings: number;
  swsSavings: number;
  totalSavings: number;
}

export interface CEPASavingsBOERow {
  boeCalcId: string;
  boeId: string;
  shipmentId: string;
  beNumber: string;
  beDate: string;
  location: string;
  invoiceNumber: string;
  supplierId: string;
  supplierName: string;
  countryOfOrigin: string;
  status: string;
  tradeAgreement: string;
  certificateOfOriginNo: string;
  certificateOfOriginDate: string;
  cooDocumented: boolean;
  cepaLineCount: number;
  totalLineCount: number;
  assessableValue: number;
  standardBcd: number;
  standardSws: number;
  standardTotalDuty: number;
  cepaBcd: number;
  cepaSws: number;
  cepaTotalDuty: number;
  bcdSavings: number;
  swsSavings: number;
  totalSavings: number;
  effectiveStandardBcd: number;
  effectiveCepaBcd: number;
  lines: CEPASavingsLineRow[];
}

export interface CEPASavingsPartSummary {
  partNumber: string;
  description: string;
  hsnCode: string;
  unit: string;
  boeCount: number;
  totalQuantity: number;
  totalAssessableValue: number;
  avgStandardBcdRate: number;
  avgCepaBcdRate: number;
  bcdSavings: number;
  swsSavings: number;
  totalSavings: number;
  unitSavings: number;
}

export interface CEPASavingsAgreementSummary {
  tradeAgreement: string;
  boeCount: number;
  lineCount: number;
  assessableValue: number;
  bcdSavings: number;
  swsSavings: number;
  totalSavings: number;
  sharePercent: number;
}

export interface CEPASavingsSupplierSummary {
  supplierId: string;
  supplierName: string;
  countryOfOrigin: string;
  boeCount: number;
  assessableValue: number;
  bcdSavings: number;
  swsSavings: number;
  totalSavings: number;
}

export interface CEPASavingsMonthlyPoint {
  period: string;
  boeCount: number;
  assessableValue: number;
  bcdSavings: number;
  swsSavings: number;
  totalSavings: number;
}

export interface CEPAComplianceIssue {
  boeCalcId: string;
  shipmentId: string;
  beNumber: string;
  beDate: string;
  supplierName: string;
  invoiceNumber: string;
  tradeAgreement: string;
  issueType: 'MISSING_COO' | 'ZERO_SAVINGS' | 'RATE_INCREASE' | string;
  severity: 'warning' | 'error' | 'info' | string;
  message: string;
  totalSavings: number;
}

export interface CEPAMissedOpportunity {
  boeCalcId: string;
  shipmentId: string;
  beNumber: string;
  beDate: string;
  supplierName: string;
  countryOfOrigin: string;
  invoiceNumber: string;
  partNumber: string;
  hsnCode: string;
  assessableValue: number;
  appliedMethod: string;
  appliedBcdRate: number;
  paidBcdAmount: number;
  suggestedAgreement: string;
  note: string;
}

export interface CEPASavingsReport {
  kpis: CEPASavingsKPIs;
  monthlyTrend: CEPASavingsMonthlyPoint[];
  byAgreement: CEPASavingsAgreementSummary[];
  bySupplier: CEPASavingsSupplierSummary[];
  byPart: CEPASavingsPartSummary[];
  boeRows: CEPASavingsBOERow[];
  complianceIssues: CEPAComplianceIssue[];
  missedOpportunities: CEPAMissedOpportunity[];
  tradeAgreements: string[];
  countries: string[];
}
