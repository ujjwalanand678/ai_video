package handlers

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/ujjwalanand678/ai_video/backend/internal/services"
)

// ProviderKeyHandler serves authenticated BYOK provider key endpoints.
// Plaintext keys are never returned in any response.
type ProviderKeyHandler struct {
	svc *services.ProviderKeyService
}

// NewProviderKeyHandler builds the handler.
func NewProviderKeyHandler(svc *services.ProviderKeyService) *ProviderKeyHandler {
	return &ProviderKeyHandler{svc: svc}
}

// List returns safe status info for each supported AI video provider.
func (h *ProviderKeyHandler) List(c *gin.Context) {
	items, err := h.svc.List(c.Request.Context(), userID(c))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load provider keys"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"providers": items})
}

// Upsert saves or replaces an encrypted per-user API key.
func (h *ProviderKeyHandler) Upsert(c *gin.Context) {
	provider := c.Param("provider")
	var body struct {
		APIKey string `json:"api_key"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	status, err := h.svc.Upsert(c.Request.Context(), userID(c), provider, body.APIKey)
	if err != nil {
		if errors.Is(err, services.ErrUnsupportedProvider) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported provider"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, status)
}

// Delete clears the user's saved key for a provider.
func (h *ProviderKeyHandler) Delete(c *gin.Context) {
	provider := c.Param("provider")
	if err := h.svc.Delete(c.Request.Context(), userID(c), provider); err != nil {
		if errors.Is(err, services.ErrUnsupportedProvider) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported provider"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to delete provider key"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"provider": provider, "deleted": true})
}
