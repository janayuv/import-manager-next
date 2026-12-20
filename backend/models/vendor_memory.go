package models

// AIVendorProfile groups learned extraction rules and expense-type aliases for a vendor/sender.
type AIVendorProfile struct {
	ID           string `json:"id"`
	EntityKind   string `json:"entityKind"` // SUPPLIER | SERVICE_PROVIDER | SENDER_DOMAIN
	EntityID     string `json:"entityId"`
	SenderDomain string `json:"senderDomain"`
	SenderEmail  string `json:"senderEmail"`
	DisplayName  string `json:"displayName"`
	RuleCount    int    `json:"ruleCount"`
	CreatedAt    string `json:"createdAt"`
	UpdatedAt    string `json:"updatedAt"`
}

// AIVendorRule represents one learned or manual rule for a vendor profile.
// Note: EXPENSE_TYPE_ALIAS rules are NEVER injected into LLM prompts — they are applied deterministically in Go.
type AIVendorRule struct {
	ID              string  `json:"id"`
	VendorProfileID string  `json:"vendorProfileId"`
	RuleType        string  `json:"ruleType"` // EXPENSE_TYPE_ALIAS | PART_COLUMN_HINT | CURRENCY_DEFAULT | INCOTERM_DEFAULT | FIELD_HINT | CUSTOM_INSTRUCTION
	SourcePattern   string  `json:"sourcePattern"`
	TargetValue     string  `json:"targetValue"`
	Confidence      float64 `json:"confidence"`
	SourceKind      string  `json:"sourceKind"` // AUTO_LEARNED | USER_CONFIRMED | MANUAL
	HitCount        int     `json:"hitCount"`
	IsEnabled       bool    `json:"isEnabled"`
	CreatedAt       string  `json:"createdAt"`
	UpdatedAt       string  `json:"updatedAt"`
}

// SaveAIVendorRuleInput creates or manually confirms a vendor memory rule.
type SaveAIVendorRuleInput struct {
	ID              string `json:"id,omitempty"`
	VendorProfileID string `json:"vendorProfileId"`
	RuleType        string `json:"ruleType"`
	SourcePattern   string `json:"sourcePattern"`
	TargetValue     string `json:"targetValue"`
	IsEnabled       bool   `json:"isEnabled"`
	PromoteConfirm  bool   `json:"promoteConfirm,omitempty"`
}

// AICorrectionEventInput records one operator edit made before approving an AI proposal.
type AICorrectionEventInput struct {
	VendorProfileID string `json:"vendorProfileId"`
	ProposalID      string `json:"proposalId"`
	RuleType        string `json:"ruleType"`
	FieldName       string `json:"fieldName"`
	RawValue        string `json:"rawValue"`
	CorrectedValue  string `json:"correctedValue"`
	CreatedBy       string `json:"createdBy"`
}

// AICorrectionOutcome describes whether an edit was auto-promoted or offered as a "Save as Vendor Rule?" chip.
type AICorrectionOutcome struct {
	EventID         string `json:"eventId"`
	PromotedRuleID  string `json:"promotedRuleId,omitempty"`
	CandidateRuleID string `json:"candidateRuleId,omitempty"`
	AutoPromoted    bool   `json:"autoPromoted"`
	CanSaveAsRule   bool   `json:"canSaveAsRule"`
	RuleType        string `json:"ruleType"`
	SourcePattern   string `json:"sourcePattern"`
	TargetValue     string `json:"targetValue"`
	Confidence      float64 `json:"confidence"`
}

// AppliedVendorRuleRef records which vendor memory rule influenced a staged proposal.
type AppliedVendorRuleRef struct {
	RuleID        string  `json:"ruleId"`
	RuleType      string  `json:"ruleType"`
	SourcePattern string  `json:"sourcePattern"`
	TargetValue   string  `json:"targetValue"`
	Confidence    float64 `json:"confidence"`
	Engine        string  `json:"engine"` // GO_POSTPROCESS | PROMPT_CONTEXT
}
