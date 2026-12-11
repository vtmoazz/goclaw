package personal

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"github.com/nextlevelbuilder/goclaw/internal/bus"
	"github.com/nextlevelbuilder/goclaw/internal/channels"
	"github.com/nextlevelbuilder/goclaw/internal/channels/typing"
	"github.com/nextlevelbuilder/goclaw/internal/channels/zalo"
	"github.com/nextlevelbuilder/goclaw/internal/channels/zalo/personal/protocol"
)

const maxTextLength = 2000

// Send delivers an outbound message to a Zalo chat.
func (c *Channel) Send(ctx context.Context, msg bus.OutboundMessage) error {
	sess := c.session()
	if !c.IsRunning() || sess == nil {
		return fmt.Errorf("zalo_personal channel not running")
	}

	// Strip markdown — Zalo does not support any markup rendering.
	msg.Content = zalo.StripMarkdown(msg.Content)

	// Stop typing indicator before sending response
	if ctrl, ok := c.typingCtrls.LoadAndDelete(msg.ChatID); ok {
		ctrl.(*typing.Controller).Stop()
	}

	threadType := protocol.ThreadTypeUser
	if c.IsGroupApproved(msg.ChatID) {
		threadType = protocol.ThreadTypeGroup
	} else if _, ok := msg.Metadata["group_id"]; ok || c.isAllowlistedGroup(msg.ChatID) {
		// An ID listed in group_allow_from is a group, so plain sends (for
		// example the "send" RPC, which carries no metadata) reach it too.
		threadType = protocol.ThreadTypeGroup
		c.MarkGroupApproved(msg.ChatID)
	}

	// Send media attachments.
	for _, media := range msg.Media {
		if protocol.IsImageFile(media.URL) {
			if err := c.sendImage(ctx, sess, msg.ChatID, threadType, media.URL, media.Caption); err != nil {
				slog.Warn("zalo_personal: failed to send image", "path", media.URL, "error", err)
			}
		} else if protocol.IsAudioFile(media.URL) {
			if err := c.sendVoice(ctx, sess, msg.ChatID, threadType, media.URL); err != nil {
				slog.Warn("zalo_personal: failed to send voice", "path", media.URL, "error", err)
			}
		} else {
			if err := c.sendFile(ctx, sess, msg.ChatID, threadType, media.URL); err != nil {
				slog.Warn("zalo_personal: failed to send file", "path", media.URL, "error", err)
			}
		}
	}

	// Send text content (if any remains after media).
	if msg.Content != "" {
		return c.sendChunkedText(ctx, sess, msg.ChatID, threadType, msg.Content)
	}
	return nil
}

// sendImage uploads and sends an image file to a Zalo thread.
func (c *Channel) sendImage(ctx context.Context, sess *protocol.Session, chatID string, threadType protocol.ThreadType, filePath, caption string) error {
	upload, err := protocol.UploadImage(ctx, sess, chatID, threadType, filePath)
	if err != nil {
		return fmt.Errorf("upload: %w", err)
	}

	_, err = protocol.SendImage(ctx, sess, chatID, threadType, upload, caption)
	return err
}

// sendFile uploads and sends a file to a Zalo thread.
func (c *Channel) sendFile(ctx context.Context, sess *protocol.Session, chatID string, threadType protocol.ThreadType, filePath string) error {
	ln := c.getListener()
	if ln == nil {
		return fmt.Errorf("listener not available for file upload")
	}
	upload, err := protocol.UploadFile(ctx, sess, ln, chatID, threadType, filePath)
	if err != nil {
		return fmt.Errorf("upload: %w", err)
	}

	_, err = protocol.SendFile(ctx, sess, chatID, threadType, upload)
	return err
}

// sendVoice uploads an audio clip and sends it as a voice message, falling
// back to a plain file attachment if Zalo rejects the voice message.
func (c *Channel) sendVoice(ctx context.Context, sess *protocol.Session, chatID string, threadType protocol.ThreadType, filePath string) error {
	ln := c.getListener()
	if ln == nil {
		return fmt.Errorf("listener not available for voice upload")
	}
	// Zalo sometimes never pushes the uploaded file's URL over the websocket,
	// so a timed-out upload is retried before giving up.
	var upload *protocol.FileUploadResult
	var err error
	for attempt := 1; attempt <= 3; attempt++ {
		if upload, err = protocol.UploadFile(ctx, sess, ln, chatID, threadType, filePath); err == nil || ctx.Err() != nil {
			break
		}
		slog.Warn("zalo_personal: voice upload failed", "attempt", attempt, "error", err)
	}
	if err != nil {
		return fmt.Errorf("upload: %w", err)
	}
	if _, err := protocol.SendVoice(ctx, sess, chatID, threadType, upload); err != nil {
		slog.Warn("zalo_personal: voice message failed, sending as file", "path", filePath, "error", err)
		_, err = protocol.SendFile(ctx, sess, chatID, threadType, upload)
		return err
	}
	slog.Info("zalo_personal: sent voice message", "chat_id", chatID, "bytes", upload.TotalSize)
	return nil
}

func (c *Channel) sendChunkedText(ctx context.Context, sess *protocol.Session, chatID string, threadType protocol.ThreadType, text string) error {
	var members map[string][]string
	if threadType == protocol.ThreadTypeGroup && strings.Contains(text, "@") {
		members = c.groupMentionTargets(ctx, sess, chatID)
	}
	for _, chunk := range channels.ChunkMarkdown(text, maxTextLength) {
		chunk = rewriteUIDMentions(chunk, members)
		mentions := buildMentions(chunk, members, sess.UID)
		if members != nil {
			slog.Info("zalo_personal: group outbound mentions", "group_id", chatID, "known_members", len(members), "mentions", len(mentions))
		}
		if _, err := protocol.SendMessageWithMentions(ctx, sess, chatID, threadType, chunk, mentions); err != nil {
			return err
		}
	}
	return nil
}
