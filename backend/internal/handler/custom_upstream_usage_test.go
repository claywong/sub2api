//go:build unit

package handler

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type carSubscriptions struct {
	service.UserSubscriptionRepository
}

func (carSubscriptions) ListActiveByUserID(_ context.Context, userID int64) ([]service.UserSubscription, error) {
	if userID != 7 {
		return nil, nil
	}
	return []service.UserSubscription{{
		UserID: 7, Status: service.SubscriptionStatusActive, ExpiresAt: time.Now().Add(time.Hour),
		Group: &service.Group{Name: "codex_b01", Status: service.StatusActive, Platform: service.PlatformOpenAI},
	}}, nil
}

func TestUpstreamGroupUsageAccess(t *testing.T) {
	t.Setenv("UPSTREAM_USAGE_ADMIN_KEY", "")
	subs := service.NewSubscriptionService(nil, carSubscriptions{}, nil, nil, nil)
	defer subs.Stop()
	h := NewSubscriptionHandler(subs, nil)
	for _, tt := range []struct {
		role  string
		uid   int64
		group string
		want  int
	}{
		{"", 0, "b01", 401},
		{"user", 7, "", 400},
		{"user", 7, "b01extra", 400},
		{"user", 7, "b02", 403},
		{"user", 8, "b01", 403},
		// The service is unconfigured. Only authorized users can reach that check.
		{"user", 7, "B01", 503},
		{"user", 7, "codex_b01", 503},
		{"user", 7, "codex-b01", 503},
		{"admin", 8, "b02", 503},
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("GET", "/api/v1/usage/upstream?group="+tt.group, nil)
		if tt.uid != 0 {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: tt.uid})
			c.Set(string(middleware.ContextKeyUserRole), tt.role)
		}
		h.GetUpstreamUsage(c)
		require.Equal(t, tt.want, w.Code, tt)
	}
}

func TestUpstreamGroupUsageExpired(t *testing.T) {
	subs, _ := (carSubscriptions{}).ListActiveByUserID(context.Background(), 7)
	subs[0].ExpiresAt = time.Now().Add(-time.Minute)
	require.False(t, hasUpstreamSubscription(subs, "codex_b01"))
}
