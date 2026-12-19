package shipment_test

import (
	"context"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/janayuv/import-manager-next/backend/database/connection"
	"github.com/janayuv/import-manager-next/backend/database/migrations"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/audit"
	"github.com/janayuv/import-manager-next/backend/services/invoice"
	"github.com/janayuv/import-manager-next/backend/services/invoice_wizard"
	"github.com/janayuv/import-manager-next/backend/services/item_master"
	"github.com/janayuv/import-manager-next/backend/services/security"
	"github.com/janayuv/import-manager-next/backend/services/shipment"
	"github.com/janayuv/import-manager-next/backend/services/supplier"
)

func setupTestService(t *testing.T) (*shipment.Service, string) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test_erp.db")
	mgr, err := connection.OpenEncrypted(dbPath, "test-key-12345")
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	t.Cleanup(func() { _ = mgr.Close() })

	if _, err := migrations.Run(context.Background(), mgr.DB(), "1.0.0", nil); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}

	auditSvc := audit.NewService(mgr.DB())
	secSvc := security.NewService(mgr.DB(), false, auditSvc)
	if _, err := secSvc.CompleteAdminSetup("admin", "StrongPass1!"); err != nil {
		t.Fatalf("admin setup: %v", err)
	}

	supSvc := supplier.NewService(mgr.DB(), secSvc, auditSvc)
	sup, err := supSvc.Create(models.SupplierInput{SupplierName: "Global Maritime Supplies", Country: "Singapore", IsActive: true})
	if err != nil {
		t.Fatalf("create test supplier: %v", err)
	}

	svc := shipment.NewService(mgr.DB(), secSvc, auditSvc)
	return svc, sup.ID
}

func TestSplitShipment3x40ftDirectAndWarehouseWorkflow(t *testing.T) {
	svc, supID := setupTestService(t)

	// Step 1: Create a shipment with 3x40ft containers
	shInput := models.ShipmentInput{
		SupplierID:      supID,
		InvoiceNumber:   "INV-3X40-001",
		InvoiceDate:     "2026-11-01",
		GoodsCategory:   "Raw Materials",
		InvoiceValue:    75000.0,
		InvoiceCurrency: "USD",
		Incoterm:        "CIF",
		ShipmentMode:    "Sea",
		ShipmentType:    "FCL",
		BLAWBNumber:     "MSCU998877",
		BLAWBDate:       "2026-11-01",
		VesselName:      "EVER GIVEN",
		ContainerNumber: "CONT-A, CONT-B, CONT-C",
		GrossWeightKg:   60000.0,
		CustomsOOCDate:  "2026-11-02",
		Status:          "customs-clearance",
		Containers: []models.ShipmentContainerInput{
			{
				ContainerNumber:   "MSCU-40-A",
				ContainerSizeType: "40FT",
				RouteType:         "DIRECT",
			},
			{
				ContainerNumber:   "MSCU-40-B",
				ContainerSizeType: "40FT",
				RouteType:         "WAREHOUSE",
				FreeDaysAllowed:   3,
				StorageRatePerDay: 500.0,
			},
			{
				ContainerNumber:   "MSCU-40-C",
				ContainerSizeType: "40FT",
				RouteType:         "WAREHOUSE",
				FreeDaysAllowed:   3,
				StorageRatePerDay: 500.0,
			},
		},
	}

	sh, err := svc.Create(shInput)
	if err != nil {
		t.Fatalf("create shipment: %v", err)
	}

	// Verify containers were created
	containers, err := svc.ListContainers(sh.ID)
	if err != nil || len(containers) != 3 {
		t.Fatalf("expected 3 containers, got %d (err=%v)", len(containers), err)
	}

	var cA, cB, cC models.ShipmentContainer
	for _, c := range containers {
		switch c.ContainerNumber {
		case "MSCU-40-A":
			cA = c
		case "MSCU-40-B":
			cB = c
		case "MSCU-40-C":
			cC = c
		}
	}

	// Step 2: Container A delivers directly to factory on 2026-11-05
	err = svc.ProcessContainerMovement(models.ContainerMovementAction{
		ShipmentID:     sh.ID,
		ContainerIDs:   []string{cA.ID},
		ActionType:     "DIRECT_DELIVER",
		DateOfDelivery: "2026-11-05",
		VehicleNumber:  "KA-01-AB-1234",
		Remarks:        "Direct delivered to plant 1",
	})
	if err != nil {
		t.Fatalf("direct deliver cA: %v", err)
	}

	// Shipment status should now be partially-delivered (1 of 3 delivered)
	shUpdated, err := svc.GetByID(sh.ID)
	if err != nil {
		t.Fatalf("get shipment: %v", err)
	}
	if shUpdated.Status != "partially-delivered" {
		t.Fatalf("expected shipment status 'partially-delivered', got %q", shUpdated.Status)
	}

	// Step 3: Containers B and C move to Central CFS Warehouse on 2026-11-06
	err = svc.ProcessContainerMovement(models.ContainerMovementAction{
		ShipmentID:    sh.ID,
		ContainerIDs:  []string{cB.ID, cC.ID},
		ActionType:    "MOVE_TO_WAREHOUSE",
		WarehouseName: "Central CFS Warehouse",
		GateInDate:    "2026-11-06",
		VehicleNumber: "KA-04-WH-5678",
		Remarks:       "Moved to buffer warehouse to avoid detention",
	})
	if err != nil {
		t.Fatalf("move cB and cC to warehouse: %v", err)
	}

	// Check warehouse dwell list
	dwellList, err := svc.GetWarehouseDwellReport("active")
	if err != nil || len(dwellList) != 2 {
		t.Fatalf("expected 2 active warehouse containers, got %d (err=%v)", len(dwellList), err)
	}
	for _, dw := range dwellList {
		if dw.WarehouseName != "Central CFS Warehouse" || dw.GateInDate != "2026-11-06" {
			t.Fatalf("unexpected dwell record: %+v", dw)
		}
	}

	// Step 4: Container B is dispatched from warehouse on 2026-11-16 (10 days in warehouse)
	err = svc.ProcessContainerMovement(models.ContainerMovementAction{
		ShipmentID:     sh.ID,
		ContainerIDs:   []string{cB.ID},
		ActionType:     "DISPATCH_FROM_WAREHOUSE",
		GateOutDate:    "2026-11-16",
		DateOfDelivery: "2026-11-16",
		VehicleNumber:  "KA-01-TR-9999",
		Remarks:        "Delivered from warehouse stage 1",
	})
	if err != nil {
		t.Fatalf("dispatch cB: %v", err)
	}

	cBUpdated, err := svc.ListContainers(sh.ID)
	if err != nil {
		t.Fatalf("list containers: %v", err)
	}
	for _, c := range cBUpdated {
		if c.ContainerNumber == "MSCU-40-B" {
			if c.DeliveryStatus != "DELIVERED" {
				t.Fatalf("expected cB DELIVERED, got %s", c.DeliveryStatus)
			}
			if c.DwellDays != 10 {
				t.Fatalf("expected cB dwell days 10, got %d", c.DwellDays)
			}
			if c.BillableDays != 7 { // 10 days - 3 free days = 7 billable days
				t.Fatalf("expected cB billable days 7, got %d", c.BillableDays)
			}
			if c.StorageCost != 3500.0 { // 7 * 500 = 3500
				t.Fatalf("expected cB storage cost 3500, got %f", c.StorageCost)
			}
		}
	}

	// Shipment should still be partially-delivered (2 of 3 delivered)
	shUpdated2, err := svc.GetByID(sh.ID)
	if err != nil {
		t.Fatalf("get shipment: %v", err)
	}
	if shUpdated2.Status != "partially-delivered" {
		t.Fatalf("expected shipment status 'partially-delivered', got %q", shUpdated2.Status)
	}

	// Step 5: Container C is dispatched from warehouse on 2026-11-20 (14 days in warehouse)
	err = svc.ProcessContainerMovement(models.ContainerMovementAction{
		ShipmentID:     sh.ID,
		ContainerIDs:   []string{cC.ID},
		ActionType:     "DISPATCH_FROM_WAREHOUSE",
		GateOutDate:    "2026-11-20",
		DateOfDelivery: "2026-11-20",
		VehicleNumber:  "KA-01-TR-8888",
		Remarks:        "Final container delivered",
	})
	if err != nil {
		t.Fatalf("dispatch cC: %v", err)
	}

	// Check final container C dwell time
	cDetail, err := svc.ListContainers(sh.ID)
	if err != nil {
		t.Fatalf("list containers: %v", err)
	}
	for _, c := range cDetail {
		if c.ContainerNumber == "MSCU-40-C" {
			if c.DwellDays != 14 {
				t.Fatalf("expected cC dwell days 14, got %d", c.DwellDays)
			}
			if c.BillableDays != 11 { // 14 - 3 = 11
				t.Fatalf("expected cC billable days 11, got %d", c.BillableDays)
			}
			if c.StorageCost != 5500.0 { // 11 * 500 = 5500
				t.Fatalf("expected cC storage cost 5500, got %f", c.StorageCost)
			}
		}
	}

	// Step 6: All 3 containers delivered -> Parent shipment status rolls up to 'delivered'
	shFinal, err := svc.GetByID(sh.ID)
	if err != nil {
		t.Fatalf("get shipment: %v", err)
	}
	if shFinal.Status != "delivered" {
		t.Fatalf("expected shipment final status 'delivered', got %q", shFinal.Status)
	}
	if shFinal.DateOfDelivery != "2026-11-20" {
		t.Fatalf("expected shipment final dateOfDelivery '2026-11-20', got %q", shFinal.DateOfDelivery)
	}

	// Step 7: Check shipment detail inspection returns all 3 containers
	shDetail, err := svc.GetDetail(sh.ID)
	if err != nil {
		t.Fatalf("get detail: %v", err)
	}
	if len(shDetail.Containers) != 3 {
		t.Fatalf("expected detail to have 3 containers, got %d", len(shDetail.Containers))
	}
}

func TestSplitShipment2Direct1Warehouse(t *testing.T) {
	svc, supID := setupTestService(t)

	shInput := models.ShipmentInput{
		SupplierID:      supID,
		InvoiceNumber:   "INV-2DIR-1WH-001",
		InvoiceDate:     "2026-11-01",
		GoodsCategory:   "Finished Goods",
		InvoiceValue:    50000.0,
		InvoiceCurrency: "EUR",
		Incoterm:        "FOB",
		ShipmentMode:    "Sea",
		ShipmentType:    "FCL",
		BLAWBNumber:     "HAPAG-12345",
		CustomsOOCDate:  "2026-11-02",
		Containers: []models.ShipmentContainerInput{
			{ContainerNumber: "HL-40-1", ContainerSizeType: "40FT", RouteType: "DIRECT"},
			{ContainerNumber: "HL-40-2", ContainerSizeType: "40FT", RouteType: "DIRECT"},
			{ContainerNumber: "HL-40-3", ContainerSizeType: "40FT", RouteType: "WAREHOUSE", FreeDaysAllowed: 5, StorageRatePerDay: 400.0},
		},
	}

	sh, err := svc.Create(shInput)
	if err != nil {
		t.Fatalf("create shipment: %v", err)
	}

	containers, err := svc.ListContainers(sh.ID)
	if err != nil || len(containers) != 3 {
		t.Fatalf("expected 3 containers, got %d", len(containers))
	}

	var c1, c2, c3 models.ShipmentContainer
	for _, c := range containers {
		switch c.ContainerNumber {
		case "HL-40-1":
			c1 = c
		case "HL-40-2":
			c2 = c
		case "HL-40-3":
			c3 = c
		}
	}

	// Deliver 2 containers directly on 2026-11-03
	err = svc.ProcessContainerMovement(models.ContainerMovementAction{
		ShipmentID:     sh.ID,
		ContainerIDs:   []string{c1.ID, c2.ID},
		ActionType:     "DIRECT_DELIVER",
		DateOfDelivery: "2026-11-03",
		VehicleNumber:  "TN-09-TR-1111",
		Remarks:        "2 containers delivered directly to factory",
	})
	if err != nil {
		t.Fatalf("direct deliver 2 containers: %v", err)
	}

	shUpdated, _ := svc.GetByID(sh.ID)
	if shUpdated.Status != "partially-delivered" {
		t.Fatalf("expected partially-delivered, got %s", shUpdated.Status)
	}

	// Move container 3 to warehouse on 2026-11-04
	err = svc.ProcessContainerMovement(models.ContainerMovementAction{
		ShipmentID:    sh.ID,
		ContainerIDs:  []string{c3.ID},
		ActionType:    "MOVE_TO_WAREHOUSE",
		WarehouseName: "Regional 3PL Warehouse",
		GateInDate:    "2026-11-04",
		Remarks:       "Moved 1 container to 3PL warehouse",
	})
	if err != nil {
		t.Fatalf("move to warehouse: %v", err)
	}

	// Dispatch container 3 from warehouse on 2026-11-12 (8 days in warehouse)
	err = svc.ProcessContainerMovement(models.ContainerMovementAction{
		ShipmentID:     sh.ID,
		ContainerIDs:   []string{c3.ID},
		ActionType:     "DISPATCH_FROM_WAREHOUSE",
		GateOutDate:    "2026-11-12",
		DateOfDelivery: "2026-11-12",
		Remarks:        "Dispatched from 3PL warehouse to factory",
	})
	if err != nil {
		t.Fatalf("dispatch from warehouse: %v", err)
	}

	c3List, _ := svc.ListContainers(sh.ID)
	for _, c := range c3List {
		if c.ContainerNumber == "HL-40-3" {
			if c.DwellDays != 8 {
				t.Fatalf("expected dwell days 8, got %d", c.DwellDays)
			}
			if c.BillableDays != 3 { // 8 - 5 free days = 3
				t.Fatalf("expected billable days 3, got %d", c.BillableDays)
			}
			if c.StorageCost != 1200.0 { // 3 * 400 = 1200
				t.Fatalf("expected storage cost 1200, got %f", c.StorageCost)
			}
		}
	}

	// Shipment now fully delivered
	shFinal, _ := svc.GetByID(sh.ID)
	if shFinal.Status != "delivered" {
		t.Fatalf("expected delivered, got %s", shFinal.Status)
	}
	if shFinal.DateOfDelivery != "2026-11-12" {
		t.Fatalf("expected dateOfDelivery 2026-11-12, got %s", shFinal.DateOfDelivery)
	}
}

func TestContainerItemHydrationSafeUpdateAndDeleteCleanup(t *testing.T) {
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "test_container_items.db")
	mgr, err := connection.OpenEncrypted(dbPath, "test-key-12345")
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	t.Cleanup(func() { _ = mgr.Close() })
	db := mgr.DB()

	if _, err := migrations.Run(context.Background(), db, "1.0.0", nil); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}

	auditSvc := audit.NewService(db)
	secSvc := security.NewService(db, false, auditSvc)
	if _, err := secSvc.CompleteAdminSetup("admin", "StrongPass1!"); err != nil {
		t.Fatalf("admin setup: %v", err)
	}

	supSvc := supplier.NewService(db, secSvc, auditSvc)
	sup, err := supSvc.Create(models.SupplierInput{SupplierName: "Global Maritime Supplies", Country: "Singapore", IsActive: true})
	if err != nil {
		t.Fatalf("create supplier: %v", err)
	}

	itemSvc := item_master.NewService(db, secSvc, auditSvc, tmp)
	p1, err := itemSvc.Create(models.ItemInput{
		PartNumber: "P-1", ItemDescription: "Copper Coil", Unit: "KG", Currency: "USD",
		UnitPrice: 10.0, HSNCode: "74081100", SupplierID: sup.ID, IsActive: true, BCD: "5", SWS: "10", IGST: "18",
	})
	if err != nil {
		t.Fatalf("create P-1: %v", err)
	}
	p2, err := itemSvc.Create(models.ItemInput{
		PartNumber: "P-2", ItemDescription: "Steel Rod", Unit: "PCS", Currency: "USD",
		UnitPrice: 20.0, HSNCode: "72142000", SupplierID: sup.ID, IsActive: true, BCD: "5", SWS: "10", IGST: "18",
	})
	if err != nil {
		t.Fatalf("create P-2: %v", err)
	}

	svc := shipment.NewService(db, secSvc, auditSvc)
	wiz := invoice_wizard.NewService(db, secSvc, auditSvc)
	invSvc := invoice.NewService(db, secSvc, auditSvc)

	// 1. Create shipment with 2 containers (C-1 40FT, C-2 20FT)
	sh, err := svc.Create(models.ShipmentInput{
		SupplierID:      sup.ID,
		InvoiceNumber:   "INV-CONT-ITEMS-001",
		InvoiceDate:     "2026-11-01",
		GoodsCategory:   "Metals",
		InvoiceValue:    2000.0,
		InvoiceCurrency: "USD",
		Incoterm:        "CIF",
		ShipmentMode:    "Sea",
		ShipmentType:    "FCL",
		ContainerNumber: "C-1, C-2",
		Status:          "customs-clearance",
		Containers: []models.ShipmentContainerInput{
			{ContainerNumber: "C-1", ContainerSizeType: "40FT", RouteType: "DIRECT"},
			{ContainerNumber: "C-2", ContainerSizeType: "20FT", RouteType: "DIRECT"},
		},
	})
	if err != nil {
		t.Fatalf("create shipment: %v", err)
	}

	containers, err := svc.ListContainers(sh.ID)
	if err != nil || len(containers) != 2 {
		t.Fatalf("expected 2 containers, got %d (err=%v)", len(containers), err)
	}
	var c1, c2 models.ShipmentContainer
	for _, c := range containers {
		switch c.ContainerNumber {
		case "C-1":
			c1 = c
		case "C-2":
			c2 = c
		}
	}

	// 2. Save invoice assigning P-1 (qty 100 across 60 + 40) to C-1 and P-2 (qty 50) to C-2
	savedInv, err := wiz.SaveInvoice(models.SaveInvoiceRequest{
		ShipmentID:           sh.ID,
		Finalize:             true,
		LineTotalDecimals:    2,
		InvoiceTotalDecimals: 2,
		Lines: []models.InvoiceLineInput{
			{ItemID: p1.ID, ContainerID: c1.ID, Quantity: 60, UnitPrice: 10},
			{ItemID: p1.ID, ContainerID: c1.ID, Quantity: 40, UnitPrice: 10},
			{ItemID: p2.ID, ContainerID: c2.ID, Quantity: 50, UnitPrice: 20},
		},
	})
	if err != nil {
		t.Fatalf("save invoice: %v", err)
	}

	// 3. Move C-1 to warehouse
	if err := svc.ProcessContainerMovement(models.ContainerMovementAction{
		ShipmentID:    sh.ID,
		ContainerIDs:  []string{c1.ID},
		ActionType:    "MOVE_TO_WAREHOUSE",
		WarehouseName: "Main CFS Warehouse",
		GateInDate:    "2026-11-05",
	}); err != nil {
		t.Fatalf("move C-1 to warehouse: %v", err)
	}

	// 4. Assert ListContainers hydrates C-1.Items (aggregated qty 100) and C-2.Items (qty 50)
	listed, err := svc.ListContainers(sh.ID)
	if err != nil || len(listed) != 2 {
		t.Fatalf("list containers: len=%d err=%v", len(listed), err)
	}
	for _, c := range listed {
		switch c.ContainerNumber {
		case "C-1":
			if len(c.Items) != 1 {
				t.Fatalf("expected C-1 to have 1 aggregated item, got %+v", c.Items)
			}
			if c.Items[0].ItemID != p1.ID || c.Items[0].PartNumber != "P-1" || c.Items[0].Quantity != 100 || c.Items[0].InvoiceID != savedInv.Invoice.ID || c.Items[0].InvoiceStatus != "Finalized" {
				t.Fatalf("unexpected C-1 item summary: %+v", c.Items[0])
			}
		case "C-2":
			if len(c.Items) != 1 {
				t.Fatalf("expected C-2 to have 1 item, got %+v", c.Items)
			}
			if c.Items[0].ItemID != p2.ID || c.Items[0].PartNumber != "P-2" || c.Items[0].Quantity != 50 {
				t.Fatalf("unexpected C-2 item summary: %+v", c.Items[0])
			}
		}
	}

	// 5. Assert GetWarehouseDwellReport("active") returns C-1 with Items containing P-1 qty 100
	dwell, err := svc.GetWarehouseDwellReport("active")
	if err != nil || len(dwell) != 1 {
		t.Fatalf("expected 1 active warehouse dwell row, got %d (err=%v)", len(dwell), err)
	}
	if dwell[0].ContainerID != c1.ID || len(dwell[0].Items) != 1 || dwell[0].Items[0].PartNumber != "P-1" || dwell[0].Items[0].Quantity != 100 {
		t.Fatalf("unexpected dwell items: %+v", dwell[0])
	}

	// 6. Call svc.Update with SyncContainers: false (without Containers) -> C-1 and C-2 remain intact & C-1 stays IN_WAREHOUSE
	if _, err := svc.Update(sh.ID, models.ShipmentInput{
		SupplierID:      sup.ID,
		InvoiceNumber:   "INV-CONT-ITEMS-001",
		InvoiceDate:     "2026-11-01",
		GoodsCategory:   "Metals",
		InvoiceValue:    2000.0,
		InvoiceCurrency: "USD",
		Incoterm:        "CIF",
		ShipmentMode:    "Sea",
		ShipmentType:    "FCL",
		ContainerNumber: "C-1, C-2",
		Status:          "in-warehouse",
		SyncContainers:  false,
	}); err != nil {
		t.Fatalf("update without syncContainers: %v", err)
	}
	afterNoSync, err := svc.ListContainers(sh.ID)
	if err != nil || len(afterNoSync) != 2 {
		t.Fatalf("expected 2 containers after SyncContainers=false, got %d (err=%v)", len(afterNoSync), err)
	}
	var noSyncC1, noSyncC2 models.ShipmentContainer
	for _, c := range afterNoSync {
		switch c.ContainerNumber {
		case "C-1":
			noSyncC1 = c
		case "C-2":
			noSyncC2 = c
		}
	}
	if noSyncC1.ID != c1.ID || noSyncC1.DeliveryStatus != "IN_WAREHOUSE" || noSyncC1.GateInDate != "2026-11-05" {
		t.Fatalf("expected C-1 to stay IN_WAREHOUSE with gate-in date, got %+v", noSyncC1)
	}
	if noSyncC2.ID != c2.ID {
		t.Fatalf("expected C-2 to remain intact, got %+v", noSyncC2)
	}

	// 7. Call svc.Update with SyncContainers: true, updating C-1 size, adding C-3, omitting C-2
	shSynced, err := svc.Update(sh.ID, models.ShipmentInput{
		SupplierID:      sup.ID,
		InvoiceNumber:   "INV-CONT-ITEMS-001",
		InvoiceDate:     "2026-11-01",
		GoodsCategory:   "Metals",
		InvoiceValue:    2000.0,
		InvoiceCurrency: "USD",
		Incoterm:        "CIF",
		ShipmentMode:    "Sea",
		ShipmentType:    "FCL",
		Status:          "in-warehouse",
		SyncContainers:  true,
		Containers: []models.ShipmentContainerInput{
			{ID: c1.ID, ContainerNumber: "C-1", ContainerSizeType: "40FT_HC", RouteType: "DIRECT"},
			{ContainerNumber: "C-3", ContainerSizeType: "40FT", RouteType: "DIRECT"},
		},
	})
	if err != nil {
		t.Fatalf("update with SyncContainers=true: %v", err)
	}
	summaryParts := strings.Split(shSynced.ContainerNumber, ",")
	for i := range summaryParts {
		summaryParts[i] = strings.TrimSpace(summaryParts[i])
	}
	sort.Strings(summaryParts)
	if len(summaryParts) != 2 || summaryParts[0] != "C-1" || summaryParts[1] != "C-3" {
		t.Fatalf("expected recomputed containerNumber to contain C-1 and C-3 (without C-2), got %q", shSynced.ContainerNumber)
	}

	afterSync, err := svc.ListContainers(sh.ID)
	if err != nil || len(afterSync) != 2 {
		t.Fatalf("expected 2 active containers after sync, got %d (err=%v)", len(afterSync), err)
	}
	var syncedC1, syncedC3 models.ShipmentContainer
	for _, c := range afterSync {
		switch c.ContainerNumber {
		case "C-1":
			syncedC1 = c
		case "C-3":
			syncedC3 = c
		}
	}
	if syncedC1.ID != c1.ID || syncedC1.ContainerSizeType != "40FT_HC" || syncedC1.DeliveryStatus != "IN_WAREHOUSE" || syncedC1.GateInDate != "2026-11-05" || syncedC1.WarehouseName != "Main CFS Warehouse" || syncedC1.RouteType != "WAREHOUSE" {
		t.Fatalf("expected C-1 movement/warehouse state preserved and size updated, got %+v", syncedC1)
	}
	if syncedC3.ID == "" || syncedC3.ContainerSizeType != "40FT" {
		t.Fatalf("expected C-3 to be created, got %+v", syncedC3)
	}

	// Verify C-2 is soft-deleted
	var c2DeletedAt string
	if err := db.QueryRow(`SELECT COALESCE(deleted_at, '') FROM shipment_containers WHERE id = ?`, c2.ID).Scan(&c2DeletedAt); err != nil {
		t.Fatalf("query deleted C-2: %v", err)
	}
	if c2DeletedAt == "" {
		t.Fatalf("expected C-2 to be soft-deleted")
	}

	// Verify P-2 invoice line now has ContainerID == ""
	invAfterSync, err := invSvc.GetDetail(savedInv.Invoice.ID)
	if err != nil {
		t.Fatalf("get invoice detail after sync: %v", err)
	}
	for _, ln := range invAfterSync.Lines {
		if ln.ItemID == p2.ID && ln.ContainerID != "" {
			t.Fatalf("expected P-2 invoice line ContainerID cleared after C-2 removal, got %q", ln.ContainerID)
		}
		if ln.ItemID == p1.ID && ln.ContainerID != c1.ID {
			t.Fatalf("expected P-1 invoice line ContainerID to remain %q, got %q", c1.ID, ln.ContainerID)
		}
	}

	// 8. DeleteContainer(C-1.ID) -> P-1 invoice lines now have ContainerID == ""
	if err := svc.DeleteContainer(c1.ID); err != nil {
		t.Fatalf("delete container C-1: %v", err)
	}
	invAfterDel, err := invSvc.GetDetail(savedInv.Invoice.ID)
	if err != nil {
		t.Fatalf("get invoice detail after delete: %v", err)
	}
	for _, ln := range invAfterDel.Lines {
		if ln.ItemID == p1.ID && ln.ContainerID != "" {
			t.Fatalf("expected P-1 invoice line ContainerID cleared after C-1 delete, got %q", ln.ContainerID)
		}
	}
}

func TestProcessContainerMovementBOEGate(t *testing.T) {
	svc, supID := setupTestService(t)

	sh, err := svc.Create(models.ShipmentInput{
		SupplierID:      supID,
		InvoiceNumber:   "INV-CONT-GATE-01",
		InvoiceDate:     "2026-11-01",
		GoodsCategory:   "Machinery",
		InvoiceValue:    12000,
		InvoiceCurrency: "USD",
		Incoterm:        "CIF",
		ShipmentMode:    "Sea",
		ShipmentType:    "FCL",
		Status:          "in-transit",
		Containers: []models.ShipmentContainerInput{
			{ContainerNumber: "CGATE-40-1", ContainerSizeType: "40FT", RouteType: "DIRECT"},
		},
	})
	if err != nil {
		t.Fatalf("create shipment: %v", err)
	}
	conts, err := svc.ListContainers(sh.ID)
	if err != nil || len(conts) != 1 {
		t.Fatalf("list containers: %v (len=%d)", err, len(conts))
	}

	// DIRECT_DELIVER rejected before BOE finalization
	if err := svc.ProcessContainerMovement(models.ContainerMovementAction{
		ShipmentID:     sh.ID,
		ContainerIDs:   []string{conts[0].ID},
		ActionType:     "DIRECT_DELIVER",
		DateOfDelivery: "2026-11-05",
	}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "boe") {
		t.Fatalf("expected BOE finalization error on DIRECT_DELIVER, got %v", err)
	}

	// MOVE_TO_WAREHOUSE allowed before BOE finalization
	if err := svc.ProcessContainerMovement(models.ContainerMovementAction{
		ShipmentID:    sh.ID,
		ContainerIDs:  []string{conts[0].ID},
		ActionType:    "MOVE_TO_WAREHOUSE",
		WarehouseName: "Port Buffer CFS",
		GateInDate:    "2026-11-05",
	}); err != nil {
		t.Fatalf("expected MOVE_TO_WAREHOUSE to succeed before BOE finalization, got %v", err)
	}

	// DISPATCH_FROM_WAREHOUSE rejected before BOE finalization
	if err := svc.ProcessContainerMovement(models.ContainerMovementAction{
		ShipmentID:     sh.ID,
		ContainerIDs:   []string{conts[0].ID},
		ActionType:     "DISPATCH_FROM_WAREHOUSE",
		GateOutDate:    "2026-11-08",
		DateOfDelivery: "2026-11-08",
	}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "boe") {
		t.Fatalf("expected BOE finalization error on DISPATCH_FROM_WAREHOUSE, got %v", err)
	}
}
