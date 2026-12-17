package handler

import (
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/pkg/upstreamusage"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

var carGroupPattern = regexp.MustCompile(`^(?:codex[_-])?(b[0-9]{1,8})$`)

func upstreamGroupName(input string) string {
	match := carGroupPattern.FindStringSubmatch(strings.ToLower(strings.TrimSpace(input)))
	if match == nil {
		return ""
	}
	return "codex_" + match[1]
}

func hasUpstreamSubscription(subs []service.UserSubscription, name string) bool {
	for i := range subs {
		s := &subs[i]
		g := s.Group
		if g != nil && g.IsActive() && g.Platform == service.PlatformOpenAI && g.Name == name &&
			s.IsActive() && !s.StartsAt.After(time.Now()) {
			return true
		}
	}
	return false
}

func (h *SubscriptionHandler) authorizeUpstreamGroup(c *gin.Context, userID int64, name string) bool {
	if role, _ := middleware.GetUserRoleFromContext(c); role == service.RoleAdmin {
		return true
	}
	subs, err := h.subscriptionService.ListActiveUserSubscriptions(c.Request.Context(), userID)
	if err != nil {
		response.ErrorFrom(c, err)
		return false
	}
	if !hasUpstreamSubscription(subs, name) {
		response.Forbidden(c, "An active subscription to this group is required")
		return false
	}
	return true
}

// GetUpstreamUsage checks local access before looking up the same name on 4code.
// GET /api/v1/usage/upstream?group=b01
func (h *SubscriptionHandler) GetUpstreamUsage(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Authentication required")
		return
	}
	name := upstreamGroupName(c.Query("group"))
	if name == "" {
		response.BadRequest(c, "Expected a group such as b01 or codex_b01")
		return
	}
	if !h.authorizeUpstreamGroup(c, subject.UserID, name) {
		return
	}
	snapshot, err := h.upstreamUsage.Lookup(c.Request.Context(), name)
	switch {
	case errors.Is(err, upstreamusage.ErrDisabled):
		response.Error(c, http.StatusServiceUnavailable, "Upstream usage is not configured")
	case errors.Is(err, upstreamusage.ErrNotFound):
		response.NotFound(c, "Upstream group unavailable")
	case err != nil:
		response.Error(c, http.StatusBadGateway, "Upstream usage unavailable")
	default:
		response.Success(c, snapshot)
	}
}
