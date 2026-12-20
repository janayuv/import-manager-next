package models

// CopilotConversation represents a saved "Ask Import Manager" chat thread.
type CopilotConversation struct {
	ID        string `json:"id"`
	UserID    string `json:"userId"`
	Title     string `json:"title"`
	Pinned    bool   `json:"pinned"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

// CopilotToolTrace records a single read-only ERP tool call executed during a turn.
type CopilotToolTrace struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	ArgsJSON   string `json:"argsJson"`
	Summary    string `json:"summary"`
	DurationMs int64  `json:"durationMs"`
	Status     string `json:"status"` // OK | ERROR
}

// CopilotKPIItem represents a single KPI metric card inside a Copilot kpi_strip block.
type CopilotKPIItem struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Hint  string `json:"hint,omitempty"`
}

// CopilotTableBlock represents a structured, CSV-exportable table block inside a Copilot message.
type CopilotTableBlock struct {
	Columns []string   `json:"columns"`
	Rows    [][]string `json:"rows"`
}

// CopilotChartSeries represents one plotted series inside a Copilot chart block.
type CopilotChartSeries struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Color string `json:"color,omitempty"`
}

// CopilotChartDatum represents one category point on a Copilot chart.
type CopilotChartDatum struct {
	Label  string             `json:"label"`
	Values map[string]float64 `json:"values"`
}

// CopilotChartBlock represents a Recharts-rendered chart block inside a Copilot message.
type CopilotChartBlock struct {
	ChartType string               `json:"chartType"` // bar | line | area
	Series    []CopilotChartSeries `json:"series"`
	Points    []CopilotChartDatum  `json:"points"`
}

// CopilotEntityLink is a clickable navigation chip to an ERP entity route.
type CopilotEntityLink struct {
	Label string `json:"label"`
	Route string `json:"route"`
	Kind  string `json:"kind,omitempty"`
}

// CopilotUIBlock is a typed, structured visual block rendered beneath an assistant reply.
type CopilotUIBlock struct {
	Kind  string              `json:"kind"` // kpi_strip | chart | table | entity_links
	Title string              `json:"title,omitempty"`
	KPIs  []CopilotKPIItem    `json:"kpis,omitempty"`
	Table *CopilotTableBlock  `json:"table,omitempty"`
	Chart *CopilotChartBlock  `json:"chart,omitempty"`
	Links []CopilotEntityLink `json:"links,omitempty"`
}

// CopilotMessage represents a persisted chat message inside ai_messages.
type CopilotMessage struct {
	ID               string             `json:"id"`
	ConversationID   string             `json:"conversationId"`
	Role             string             `json:"role"` // user | assistant | tool
	ContentMarkdown  string             `json:"contentMarkdown"`
	ToolCalls        []CopilotToolTrace `json:"toolCalls"`
	Blocks           []CopilotUIBlock   `json:"blocks"`
	ModelUsed        string             `json:"modelUsed"`
	PromptTokens     int64              `json:"promptTokens"`
	CompletionTokens int64              `json:"completionTokens"`
	CreatedAt        string             `json:"createdAt"`
}

// CopilotSendInput is the payload passed from the frontend to SendMessage.
type CopilotSendInput struct {
	ConversationID string `json:"conversationId"`
	Message        string `json:"message"`
	RunID          string `json:"runId,omitempty"`
}

// CopilotSendResult returns the completed assistant turn and conversation metadata.
type CopilotSendResult struct {
	RunID          string              `json:"runId"`
	Conversation   CopilotConversation `json:"conversation"`
	UserMessage    CopilotMessage      `json:"userMessage"`
	AssistantMsg   CopilotMessage      `json:"assistantMessage"`
	UsedFallback   bool                `json:"usedFallback"`
	ToolCallsCount int                 `json:"toolCallsCount"`
}
