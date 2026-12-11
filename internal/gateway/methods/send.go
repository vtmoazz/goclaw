package methods

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/nextlevelbuilder/goclaw/internal/bus"
	"github.com/nextlevelbuilder/goclaw/internal/gateway"
	"github.com/nextlevelbuilder/goclaw/internal/i18n"
	"github.com/nextlevelbuilder/goclaw/internal/store"
	"github.com/nextlevelbuilder/goclaw/pkg/protocol"
)

// SendMethods handles the "send" RPC for routing outbound messages to channels.
// Matching TS src/gateway/server-methods/send.ts.
type SendMethods struct {
	msgBus *bus.MessageBus
}

func NewSendMethods(msgBus *bus.MessageBus) *SendMethods {
	return &SendMethods{msgBus: msgBus}
}

func (m *SendMethods) Register(router *gateway.MethodRouter) {
	router.Register(protocol.MethodSend, m.handleSend)
}

func (m *SendMethods) handleSend(ctx context.Context, client *gateway.Client, req *protocol.RequestFrame) {
	locale := store.LocaleFromContext(ctx)
	var params struct {
		Channel string   `json:"channel"`
		To      string   `json:"to"`
		Message string   `json:"message"`
		Media   []string `json:"media"` // optional files under the agent workspace root
	}
	if req.Params != nil {
		json.Unmarshal(req.Params, &params)
	}

	if params.Channel == "" {
		client.SendResponse(protocol.NewErrorResponse(req.ID, protocol.ErrInvalidRequest, i18n.T(locale, i18n.MsgRequired, "channel")))
		return
	}
	if params.To == "" {
		client.SendResponse(protocol.NewErrorResponse(req.ID, protocol.ErrInvalidRequest, i18n.T(locale, i18n.MsgRequired, "to")))
		return
	}
	media, err := sendMediaAttachments(params.Media)
	if err != nil {
		client.SendResponse(protocol.NewErrorResponse(req.ID, protocol.ErrInvalidRequest, err.Error()))
		return
	}
	if params.Message == "" && len(media) == 0 {
		client.SendResponse(protocol.NewErrorResponse(req.ID, protocol.ErrInvalidRequest, i18n.T(locale, i18n.MsgMsgRequired)))
		return
	}

	m.msgBus.PublishOutbound(bus.OutboundMessage{
		Channel: params.Channel,
		ChatID:  params.To,
		Content: params.Message,
		Media:   media,
	})

	client.SendResponse(protocol.NewOKResponse(req.ID, map[string]any{
		"ok":      true,
		"channel": params.Channel,
		"to":      params.To,
	}))
}

// sendMediaRoot is the only directory the send RPC may attach files from.
const sendMediaRoot = "/app/workspace/"

// sendMediaAttachments validates attachment paths for the send RPC: each must
// be an existing regular file inside sendMediaRoot.
func sendMediaAttachments(paths []string) ([]bus.MediaAttachment, error) {
	var out []bus.MediaAttachment
	for _, p := range paths {
		clean := filepath.Clean(p)
		if !strings.HasPrefix(clean, sendMediaRoot) {
			return nil, errSendMedia("media path must be under " + sendMediaRoot)
		}
		if real, err := filepath.EvalSymlinks(clean); err != nil || !strings.HasPrefix(real, sendMediaRoot) {
			return nil, errSendMedia("media file not found: " + filepath.Base(clean))
		}
		if info, err := os.Stat(clean); err != nil || !info.Mode().IsRegular() {
			return nil, errSendMedia("media file not found: " + filepath.Base(clean))
		}
		out = append(out, bus.MediaAttachment{URL: clean})
	}
	return out, nil
}

type errSendMedia string

func (e errSendMedia) Error() string { return string(e) }
