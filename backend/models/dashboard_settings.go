package models

// DashboardFilter scopes KPI analytics by Indian Financial Year (Apr-Mar) or date range.
type DashboardFilter struct {
	FinancialYear string `json:"financialYear"` // e.g. "2026-27" or "all"
	StartDate     string `json:"startDate"`
	EndDate       string `json:"endDate"`
	ForceRefresh  bool   `json:"forceRefresh"`
}

// DashboardKPIs summarizes real database counts and INR financial sums across ERP modules.
type DashboardKPIs struct {
	TotalSuppliers          int     `json:"totalSuppliers"`
	ActiveSuppliers         int     `json:"activeSuppliers"`
	TotalShipments          int     `json:"totalShipments"`
	PendingShipments        int     `json:"pendingShipments"`
	CompletedShipments      int     `json:"completedShipments"`
	OverdueETACount         int     `json:"overdueEtaCount"`
	ShipmentsMissingBOE     int     `json:"shipmentsMissingBoe"`
	ShipmentsMissingExpense int     `json:"shipmentsMissingExpense"`
	TotalInvoices           int     `json:"totalInvoices"`
	PendingBOEs             int     `json:"pendingBoes"`
	ReconciledBOEs          int     `json:"reconciledBoes"`
	TotalImportValueINR     float64 `json:"totalImportValueInr"`
	TotalCustomsDutyINR     float64 `json:"totalCustomsDutyInr"`
	TotalBasicExpensesINR   float64 `json:"totalBasicExpensesInr"`
	TotalGrossExpensesINR   float64 `json:"totalGrossExpensesInr"`
	OpenExceptionCount          int     `json:"openExceptionCount"`
	SLABreachCount              int     `json:"slaBreachCount"`
	OpenIncidentCount           int     `json:"openIncidentCount"`
	OverdueInsurancePolicyCount  int     `json:"overdueInsurancePolicyCount"`
	OverdueInsuranceReminderDays int     `json:"overdueInsuranceReminderDays,omitempty"`
	WorkflowHealthScore          float64 `json:"workflowHealthScore"`
	BackupHealthStatus      string  `json:"backupHealthStatus,omitempty"`
	LastBackupHoursAgo      float64 `json:"lastBackupHoursAgo,omitempty"`
}

// DashboardMonthlyTrend captures month-by-month shipment volume, assessable import value, customs duty & basic spend.
type DashboardMonthlyTrend struct {
	Period           string  `json:"period"` // YYYY-MM
	Shipments        int     `json:"shipments"`
	ImportValueINR   float64 `json:"importValueInr"`
	CustomsDutyINR   float64 `json:"customsDutyInr"`
	BasicExpensesINR float64 `json:"basicExpensesInr"`
}

// DashboardSupplierSummary breaks down import activity by supplier.
type DashboardSupplierSummary struct {
	SupplierID         string  `json:"supplierId"`
	SupplierName       string  `json:"supplierName"`
	ShipmentCount      int     `json:"shipmentCount"`
	TotalAssessableINR float64 `json:"totalAssessableInr"`
	TotalDutyINR       float64 `json:"totalDutyInr"`
}

// DashboardStatusCount breaks down shipment counts by lifecycle status.
type DashboardStatusCount struct {
	Status string `json:"status"`
	Count  int    `json:"count"`
}

// DashboardActivityItem displays recent audit trail mutations.
type DashboardActivityItem struct {
	ID        int64  `json:"id"`
	TableName string `json:"tableName"`
	RowID     string `json:"rowId"`
	Action    string `json:"action"`
	UserID    string `json:"userId"`
	CreatedAt string `json:"createdAt"`
}

// DashboardAlertItem highlights actionable operational exceptions.
type DashboardAlertItem struct {
	Kind             string `json:"kind"`
	Severity         string `json:"severity"` // info, warning, critical
	Title            string `json:"title"`
	Count            int    `json:"count"`
	NavigationTarget string `json:"navigationTarget"`
}

// DashboardOverview bundles all live KPIs, charts, alerts, and cache status.
type DashboardOverview struct {
	FinancialYear      string                     `json:"financialYear"`
	StartDate          string                     `json:"startDate"`
	EndDate            string                     `json:"endDate"`
	AvailableFYs       []string                   `json:"availableFys"`
	KPIs               DashboardKPIs              `json:"kpis"`
	MonthlyTrends      []DashboardMonthlyTrend    `json:"monthlyTrends"`
	SupplierBreakdown  []DashboardSupplierSummary `json:"supplierBreakdown"`
	StatusBreakdown    []DashboardStatusCount     `json:"statusBreakdown"`
	RecentActivity     []DashboardActivityItem    `json:"recentActivity"`
	Alerts             []DashboardAlertItem       `json:"alerts"`
	CacheHit           bool                       `json:"cacheHit"`
	GeneratedAt        string                     `json:"generatedAt"`
	LastSnapshotDate   string                     `json:"lastSnapshotDate"`
}

// DashboardArrivingShipmentItem represents an active shipment arriving within 7 days or past ETA.
type DashboardArrivingShipmentItem struct {
	ShipmentID    string `json:"shipmentId"`
	InvoiceNumber string `json:"invoiceNumber"`
	SupplierName  string `json:"supplierName"`
	ShipmentMode  string `json:"shipmentMode"`
	BLAWBNumber   string `json:"blAwbNumber"`
	ETA           string `json:"eta"`
	DaysUntilETA  int    `json:"daysUntilEta"`
	IsOverdue     bool   `json:"isOverdue"`
	Status        string `json:"status"`
}

// DashboardDeliveredNoExpenseItem represents a delivered shipment with zero active expense bills.
type DashboardDeliveredNoExpenseItem struct {
	ShipmentID        string `json:"shipmentId"`
	InvoiceNumber     string `json:"invoiceNumber"`
	SupplierName      string `json:"supplierName"`
	DeliveryDate      string `json:"deliveryDate"`
	DaysSinceDelivery int    `json:"daysSinceDelivery"`
	BENumber          string `json:"beNumber"`
	Status            string `json:"status"`
}

// DashboardBOEDonePendingDeliveryItem represents a shipment with finalized/reconciled BOE awaiting delivery.
type DashboardBOEDonePendingDeliveryItem struct {
	ShipmentID       string `json:"shipmentId"`
	InvoiceNumber    string `json:"invoiceNumber"`
	SupplierName     string `json:"supplierName"`
	BENumber         string `json:"beNumber"`
	BOECompletedDate string `json:"boeCompletedDate"`
	DaysSinceBOE     int    `json:"daysSinceBoe"`
	Status           string `json:"status"`
	ETA              string `json:"eta"`
}

// DashboardActionQueues bundles the SQL-backed daily operational queues for the Command Center.
type DashboardActionQueues struct {
	GeneratedAt              string                                `json:"generatedAt"`
	ArrivingThisWeek         []DashboardArrivingShipmentItem       `json:"arrivingThisWeek"`
	OverdueETACount          int                                   `json:"overdueEtaCount"`
	DeliveredMissingExpenses []DashboardDeliveredNoExpenseItem     `json:"deliveredMissingExpenses"`
	BOEDoneDeliveryPending   []DashboardBOEDonePendingDeliveryItem `json:"boeDoneDeliveryPending"`
}

// ModuleDisplaySettings customizes per-module field case, precision, visibility, and pagination.
type ModuleDisplaySettings struct {
	VisibleFields    []string          `json:"visibleFields"`
	ItemsPerPage     int               `json:"itemsPerPage"`
	DecimalPrecision int               `json:"decimalPrecision"`
	DateFormat       string            `json:"dateFormat"`
	FieldCases       map[string]string `json:"fieldCases"`
}

// NotificationPreferences stores persistent per-company/UI toast and alert preferences.
type NotificationPreferences struct {
	Position        string   `json:"position"`        // "top-right" | "bottom-right" | "top-center" | "bottom-center"
	QuietMode       bool     `json:"quietMode"`
	SoundEnabled    bool     `json:"soundEnabled"`
	ShowProgressBar bool     `json:"showProgressBar"`
	CompactMode     bool     `json:"compactMode"`
	MutedCategories []string `json:"mutedCategories"`
}

// NotificationFeedItem represents a live actionable ERP notification surfaced in the header Notification Center.
type NotificationFeedItem struct {
	ID               string `json:"id"`
	Category         string `json:"category"` // shipments | insurance | tally | gmail | rodtep | customs | backup | operations
	Severity         string `json:"severity"` // critical | warning | info
	Title            string `json:"title"`
	Subtitle         string `json:"subtitle"`
	Count            int    `json:"count"`
	NavigationTarget string `json:"navigationTarget"`
	Fingerprint      string `json:"fingerprint"`
	Acknowledgeable  bool   `json:"acknowledgeable,omitempty"`
	AlertID          string `json:"alertId,omitempty"`
	UpdatedAt        string `json:"updatedAt,omitempty"`
}

// NotificationFeed bundles live permission-filtered ERP alerts for the Notification Center.
type NotificationFeed struct {
	GeneratedAt   string                 `json:"generatedAt"`
	CriticalCount int                    `json:"criticalCount"`
	TotalCount    int                    `json:"totalCount"`
	Items         []NotificationFeedItem `json:"items"`
}

// AppSettingsProfile mirrors all persistent ERP formatting, precision, and appearance settings.
type AppSettingsProfile struct {
	SchemaVersion        int                              `json:"schemaVersion"`
	Theme                string                           `json:"theme"` // default | steel
	Mode                 string                           `json:"mode"`  // light | dark | system
	LineTotalDecimals    int                              `json:"lineTotalDecimals"`    // 0 | 2
	InvoiceTotalDecimals int                              `json:"invoiceTotalDecimals"` // 0 | 2
	NumberFormat         string                           `json:"numberFormat"`         // en-IN | en-US
	DateFormat           string                           `json:"dateFormat"`           // DD/MM/YYYY | YYYY-MM-DD | MM/DD/YYYY
	TextFormat           string                           `json:"textFormat"`           // preserve | uppercase | titlecase
	Modules              map[string]ModuleDisplaySettings `json:"modules"`
	Notifications        *NotificationPreferences         `json:"notifications,omitempty"`
	UpdatedAt            string                           `json:"updatedAt"`
}
