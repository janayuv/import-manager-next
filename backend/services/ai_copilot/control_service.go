package ai_copilot

import (
	"github.com/janayuv/import-manager-next/backend/models"
)

// ControlService is the thin Wails-bound RPC facade for "Ask Import Manager" Copilot.
// Internal lifecycle methods (SetDB, SetEventEmitter, CancelAllRuns) are intentionally excluded.
type ControlService struct {
	svc *Service
}

// NewControlService wraps a Copilot Service for Wails binding.
func NewControlService(svc *Service) *ControlService {
	return &ControlService{svc: svc}
}

func (c *ControlService) ListConversations() ([]models.CopilotConversation, error) {
	return c.svc.ListConversations()
}

func (c *ControlService) GetConversationMessages(conversationID string) ([]models.CopilotMessage, error) {
	return c.svc.GetConversationMessages(conversationID)
}

func (c *ControlService) SendMessage(input models.CopilotSendInput) (models.CopilotSendResult, error) {
	return c.svc.SendMessage(input)
}

func (c *ControlService) CancelRun(runID string) bool {
	return c.svc.CancelRun(runID)
}

func (c *ControlService) RenameConversation(conversationID, title string) (models.CopilotConversation, error) {
	return c.svc.RenameConversation(conversationID, title)
}

func (c *ControlService) TogglePinConversation(conversationID string, pinned bool) (models.CopilotConversation, error) {
	return c.svc.TogglePinConversation(conversationID, pinned)
}

func (c *ControlService) DeleteConversation(conversationID string) error {
	return c.svc.DeleteConversation(conversationID)
}
