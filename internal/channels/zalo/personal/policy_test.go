package personal

import (
	"context"
	"testing"

	"github.com/nextlevelbuilder/goclaw/internal/config"
)

func TestCheckGroupPolicy_GroupAllowFromDecidesByGroupID(t *testing.T) {
	ch, err := New(config.ZaloPersonalConfig{
		AllowFrom:      nil,
		DMPolicy:       "open",
		GroupPolicy:    "allowlist",
		GroupAllowFrom: config.FlexibleStringSlice{"group-1"},
	}, nil, nil, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	if !ch.checkGroupPolicy(context.Background(), "any-member", "group-1") {
		t.Error("listed group must be allowed for any member")
	}
	if ch.checkGroupPolicy(context.Background(), "any-member", "group-2") {
		t.Error("unlisted group must be rejected")
	}
	if !ch.IsAllowed("stranger") {
		t.Error("empty allow_from must leave direct messages open")
	}
}
