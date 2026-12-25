package ai_copilot_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janayuv/import-manager-next/backend/database/connection"
	"github.com/janayuv/import-manager-next/backend/database/migrations"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/ai"
	"github.com/janayuv/import-manager-next/backend/services/ai_copilot"
	"github.com/janayuv/import-manager-next/backend/services/audit"
	"github.com/janayuv/import-manager-next/backend/services/cepa"
	"github.com/janayuv/import-manager-next/backend/services/dashboard"
	"github.com/janayuv/import-manager-next/backend/services/expense_reports"
	"github.com/janayuv/import-manager-next/backend/services/reports"
	"github.com/janayuv/import-manager-next/backend/services/rodtep"
	"github.com/janayuv/import-manager-next/backend/services/security"
)

type fakeCopilotAI struct {
	turnsUsed      int
	turnLimit      int
	enabled        bool
	calls          int
	lastPinnedModel string
	script         []ai.ToolTurnResponse
	onTurn         func(ctx context.Context, req ai.ToolTurnRequest)
}

func (f *fakeCopilotAI) ExecuteToolTurn(ctx context.Context, req ai.ToolTurnRequest) (ai.ToolTurnResponse, error) {
	if f.onTurn != nil {
		f.onTurn(ctx, req)
	}
	f.lastPinnedModel = req.PinnedModel
	idx := f.calls
	f.calls++
	if idx < len(f.script) {
		r := f.script[idx]
		if req.OnDelta != nil && len(r.ToolCalls) == 0 && r.Text != "" {
			req.OnDelta(r.Text)
		}
		return r, nil
	}
	return ai.ToolTurnResponse{
		Provider:  "local",
		ModelUsed: "mock-model",
		Text:      "Done.",
	}, nil
}

func (f *fakeCopilotAI) CheckAndConsumeCopilotTurn(limit int) error {
	if limit > 0 && f.turnsUsed >= limit {
		return errors.New("copilot daily turn limit reached")
	}
	f.turnsUsed++
	return nil
}

func (f *fakeCopilotAI) GetSettings() (models.AISettings, error) {
	lim := f.turnLimit
	if lim == 0 {
		lim = 50
	}
	return models.AISettings{
		Enabled:               f.enabled,
		CopilotDailyTurnLimit: lim,
	}, nil
}

func openMigratedDB(t *testing.T, name string) *connection.Manager {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), name)
	mgr, err := connection.OpenEncrypted(dbPath, "test-copilot-key-0123456789abcdef")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = mgr.Close() })
	if _, err := migrations.Run(context.Background(), mgr.DB(), "2.18.1", nil); err != nil {
		t.Fatalf("migrate db: %v", err)
	}
	return mgr
}

func TestCopilot_All12ToolsAndPersistence(t *testing.T) {
	mgr := openMigratedDB(t, "copilot.db")
	db := mgr.DB()

	// Seed minimal ERP records
	_, err := db.Exec(`INSERT INTO suppliers (id, supplier_name, country, email, is_active) VALUES ('sup1', 'Tokyo Parts Co', 'Japan', 'sales@tokyo.jp', 1)`)
	if err != nil {
		t.Fatalf("seed supplier: %v", err)
	}
	_, err = db.Exec(`INSERT INTO shipments (id, supplier_id, invoice_number, invoice_date, goods_category, invoice_value, invoice_currency, incoterm, shipment_mode, status, eta)
		VALUES ('ship1', 'sup1', 'INV-2026-01', '2026-10-01', 'Components', 10000, 'USD', 'FOB', 'Sea', 'In Transit', '2026-12-25')`)
	if err != nil {
		t.Fatalf("seed shipment: %v", err)
	}
	_, err = db.Exec(`INSERT INTO rodtep_scrips (id, scrip_number, scrip_port_code, acquisition_type, issue_date, expiry_date, original_value_paise, opening_balance_paise, confirmed_balance_paise, pending_allocated_paise, status)
		VALUES ('sc1', 'ROD-001', 'INMAA1', 'DIRECT_GENERATION', '2026-01-01', '2027-01-15', 500000, 500000, 500000, 100000, 'ACTIVE')`)
	if err != nil {
		t.Fatalf("seed rodtep: %v", err)
	}

	aud := audit.NewService(db)
	sec := security.NewService(db, false, aud)
	if _, err := sec.CompleteAdminSetup("admin", "StrongPass1!"); err != nil {
		t.Fatalf("admin setup failed: %v", err)
	}
	fakeAI := &fakeCopilotAI{
		enabled:   true,
		turnLimit: 5,
		script: []ai.ToolTurnResponse{
			{
				Provider:  "local",
				ModelUsed: "qwen2.5:14b",
				ToolCalls: []ai.ToolCall{
					{ID: "t1", Name: "get_dashboard_overview", ArgumentsJSON: `{"financialYear":"all"}`},
					{ID: "t2", Name: "search_shipments", ArgumentsJSON: `{"query":"INV-2026-01"}`},
					{ID: "t3", Name: "get_shipment_full_dossier", ArgumentsJSON: `{"shipmentIdOrInvoice":"INV-2026-01"}`},
					{ID: "t4", Name: "analyze_part_landed_cost", ArgumentsJSON: `{}`},
					{ID: "t5", Name: "forecast_duty_and_cashflow", ArgumentsJSON: `{"days":60}`},
					{ID: "t6", Name: "query_expenses_and_cha_perf", ArgumentsJSON: `{"viewMode":"summary-by-provider"}`},
					{ID: "t7", Name: "query_rodtep_scrips", ArgumentsJSON: `{"portCode":"INMAA1"}`},
					{ID: "t8", Name: "query_cepa_compliance", ArgumentsJSON: `{}`},
					{ID: "t9", Name: "query_supplier_price_trends", ArgumentsJSON: `{}`},
					{ID: "t10", Name: "query_po_and_advances", ArgumentsJSON: `{}`},
				},
			},
			{
				Provider:         "local",
				ModelUsed:        "qwen2.5:14b",
				Text:             "Here is your **live ERP summary** for INV-2026-01.",
				PromptTokens:     200,
				CompletionTokens: 60,
			},
		},
	}

	svc := ai_copilot.NewService(db, sec, aud, ai_copilot.ServiceDeps{
		AIRunner:       fakeAI,
		Dashboard:      dashboard.NewService(db, sec, aud),
		Reports:        reports.NewService(db, sec, aud),
		CEPA:           cepa.NewService(db, sec),
		RoDTEP:         rodtep.NewService(db, sec, aud),
		ExpenseReports: expense_reports.NewService(db, sec),
	})

	var events []string
	svc.SetEventEmitter(func(name string, data any) {
		events = append(events, name)
	})

	res, err := svc.SendMessage(models.CopilotSendInput{Message: "Give me a full check"})
	if err != nil {
		t.Fatalf("SendMessage failed: %v", err)
	}
	if res.ToolCallsCount != 10 {
		t.Fatalf("expected 10 tool calls, got %d", res.ToolCallsCount)
	}
	if fakeAI.lastPinnedModel != "qwen2.5:14b" {
		t.Fatalf("expected round 1 pinned to qwen2.5:14b, got %q", fakeAI.lastPinnedModel)
	}
	for _, tc := range res.AssistantMsg.ToolCalls {
		if tc.Status != "OK" {
			t.Errorf("tool %s failed: %s", tc.Name, tc.Summary)
		}
	}
	if len(res.AssistantMsg.Blocks) == 0 {
		t.Fatalf("expected structured UI blocks from tools")
	}

	// Verify conversation persisted & remaining 2 tools work too.
	fakeAI.script = []ai.ToolTurnResponse{
		{
			Provider:  "local",
			ModelUsed: "qwen2.5:14b",
			ToolCalls: []ai.ToolCall{
				{ID: "t11", Name: "query_tally_sync_status", ArgumentsJSON: `{}`},
				{ID: "t12", Name: "simulate_landed_cost_whatif", ArgumentsJSON: `{"fobForeign":10000,"exchangeRate":85,"bcdPct":7.5,"compareFXDelta":2}`},
			},
		},
		{Provider: "local", ModelUsed: "qwen2.5:14b", Text: "Simulated."},
	}
	fakeAI.calls = 0
	res2, err := svc.SendMessage(models.CopilotSendInput{
		ConversationID: res.Conversation.ID,
		Message:        "Also check tally & simulate",
	})
	if err != nil {
		t.Fatalf("second SendMessage failed: %v", err)
	}
	if res2.ToolCallsCount != 2 {
		t.Fatalf("expected 2 tool calls, got %d", res2.ToolCallsCount)
	}
	for _, tc := range res2.AssistantMsg.ToolCalls {
		if tc.Status != "OK" {
			t.Errorf("tool %s failed: %s", tc.Name, tc.Summary)
		}
	}

	convs, err := svc.ListConversations()
	if err != nil || len(convs) != 1 {
		t.Fatalf("expected 1 conversation, got %d err=%v", len(convs), err)
	}
	msgs, err := svc.GetConversationMessages(res.Conversation.ID)
	if err != nil || len(msgs) != 4 {
		t.Fatalf("expected 4 persisted messages, got %d err=%v", len(msgs), err)
	}

	// Verify SetDB switches company cleanly & isolates conversations.
	mgr2 := openMigratedDB(t, "company2.db")
	sec.SetDB(mgr2.DB())
	aud.SetDB(mgr2.DB())
	svc.SetDB(mgr2.DB())
	convs2, err := svc.ListConversations()
	if err != nil || len(convs2) != 0 {
		t.Fatalf("expected 0 conversations after SetDB switch, got %d err=%v", len(convs2), err)
	}

	// Verify events emitted include run_started, tool_start, tool_done, delta, blocks, completed.
	joinedEvents := strings.Join(events, ",")
	for _, ev := range []string{"copilot:run_started", "copilot:tool_start", "copilot:tool_done", "copilot:delta", "copilot:blocks", "copilot:completed"} {
		if !strings.Contains(joinedEvents, ev) {
			t.Errorf("missing event %q in %v", ev, events)
		}
	}

	// Sanity check JSON serialization of ToolDefinitions.
	if b, err := json.Marshal(ai_copilot.ToolDefinitions()); err != nil || len(b) < 200 {
		t.Fatalf("invalid tool definitions JSON: err=%v len=%d", err, len(b))
	}
}

func TestCopilot_PreservesThoughtSignatureAcrossRounds(t *testing.T) {
	mgr := openMigratedDB(t, "copilot_sig.db")
	db := mgr.DB()

	aud := audit.NewService(db)
	sec := security.NewService(db, false, aud)
	if _, err := sec.CompleteAdminSetup("admin", "StrongPass1!"); err != nil {
		t.Fatalf("admin setup failed: %v", err)
	}

	var round1Messages []ai.ToolMessage
	roundIdx := 0
	fakeAI := &fakeCopilotAI{
		enabled:   true,
		turnLimit: 5,
		script: []ai.ToolTurnResponse{
			{
				Provider:  ai.ProviderGoogle,
				ModelUsed: "gemini-2.5-flash",
				ToolCalls: []ai.ToolCall{
					{
						ID:               "gem_tc_1",
						Name:             "search_shipments",
						ArgumentsJSON:    `{"query":"5422208"}`,
						ThoughtSignature: "sig_round0_xyz",
					},
				},
			},
			{
				Provider:  ai.ProviderGoogle,
				ModelUsed: "gemini-2.5-flash",
				Text:      "Found shipment 5422208.",
			},
		},
		onTurn: func(_ context.Context, req ai.ToolTurnRequest) {
			if roundIdx == 1 {
				round1Messages = append([]ai.ToolMessage(nil), req.Messages...)
			}
			roundIdx++
		},
	}

	svc := ai_copilot.NewService(db, sec, aud, ai_copilot.ServiceDeps{
		AIRunner: fakeAI,
	})

	if _, err := svc.SendMessage(models.CopilotSendInput{Message: "5422208 boe invoice no"}); err != nil {
		t.Fatalf("SendMessage failed: %v", err)
	}

	foundSig := false
	for _, m := range round1Messages {
		if m.Role == "assistant" && len(m.ToolCalls) == 1 {
			if m.ToolCalls[0].ThoughtSignature == "sig_round0_xyz" {
				foundSig = true
			}
		}
	}
	if !foundSig {
		t.Fatalf("expected Round 1 assistant ToolMessage to preserve ThoughtSignature=sig_round0_xyz, got %+v", round1Messages)
	}
}
