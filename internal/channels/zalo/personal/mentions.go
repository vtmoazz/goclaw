package personal

import (
	"context"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/nextlevelbuilder/goclaw/internal/channels/zalo/personal/protocol"
)

// groupMemberTTL bounds how long a fetched member list is trusted before the
// next outbound group message refreshes it.
const groupMemberTTL = 10 * time.Minute

// groupMembers is a per-group cache of member user ID → display names.
type groupMembers struct {
	mu        sync.Mutex
	names     map[string][]string // uid → names (display name, Zalo name)
	fetchedAt time.Time
}

func (c *Channel) groupMemberCache(groupID string) *groupMembers {
	v, _ := c.groupMemberCaches.LoadOrStore(groupID, &groupMembers{names: map[string][]string{}})
	return v.(*groupMembers)
}

// rememberGroupMember records a member seen in an inbound group message so
// mentions work even when the member list fetch fails.
func (c *Channel) rememberGroupMember(groupID, uid, name string) {
	if uid == "" || name == "" {
		return
	}
	gm := c.groupMemberCache(groupID)
	gm.mu.Lock()
	gm.names[uid] = appendName(gm.names[uid], name)
	gm.mu.Unlock()
}

// groupMentionTargets returns uid → names for a group, refreshing the member
// list from Zalo when the cached copy is stale.
func (c *Channel) groupMentionTargets(ctx context.Context, sess *protocol.Session, groupID string) map[string][]string {
	gm := c.groupMemberCache(groupID)
	gm.mu.Lock()
	defer gm.mu.Unlock()

	if time.Since(gm.fetchedAt) > groupMemberTTL {
		fetchCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		members, err := protocol.FetchGroupMembers(fetchCtx, sess, groupID)
		cancel()
		if err != nil {
			slog.Warn("zalo_personal: fetch group members for mentions failed", "group_id", groupID, "error", err)
		} else {
			slog.Info("zalo_personal: fetched group members for mentions", "group_id", groupID, "members", len(members))
			if len(members) > 0 {
				gm.fetchedAt = time.Now()
			}
			for _, m := range members {
				gm.names[m.UserID] = appendName(appendName(gm.names[m.UserID], m.DisplayName), m.ZaloName)
			}
		}
	}

	out := make(map[string][]string, len(gm.names))
	for uid, names := range gm.names {
		out[uid] = append([]string(nil), names...)
	}
	return out
}

func appendName(names []string, name string) []string {
	name = strings.TrimSpace(name)
	if name == "" {
		return names
	}
	for _, n := range names {
		if n == name {
			return names
		}
	}
	return append(names, name)
}

// rewriteUIDMentions replaces "@<uid>" of a known member with "@<name>", so
// an agent that tags by user ID still produces a readable, taggable message.
func rewriteUIDMentions(text string, members map[string][]string) string {
	if !strings.Contains(text, "@") {
		return text
	}
	var b strings.Builder
	for i := 0; i < len(text); {
		if text[i] == '@' {
			j := i + 1
			for j < len(text) && text[j] >= '0' && text[j] <= '9' {
				j++
			}
			if names := members[text[i+1:j]]; j > i+1 && len(names) > 0 {
				b.WriteString("@")
				b.WriteString(names[0])
				i = j
				continue
			}
		}
		b.WriteByte(text[i])
		i++
	}
	return b.String()
}

// buildMentions finds "@Name" in text for every known member name and returns
// Zalo mention ranges. Positions and lengths count UTF-16 code units, as Zalo
// clients do, and each range includes the "@". The longest matching name wins,
// matching ignores case, and a name only matches when it is not followed by a
// letter or digit (so "@Tom" does not tag inside "@Tommy").
func buildMentions(text string, members map[string][]string, selfUID string) []protocol.TMention {
	type candidate struct {
		uid  string
		name string
	}
	var cands []candidate
	for uid, names := range members {
		if uid == "" || uid == selfUID {
			continue
		}
		for _, n := range names {
			cands = append(cands, candidate{uid: uid, name: n})
		}
	}
	if len(cands) == 0 {
		return nil
	}
	sort.SliceStable(cands, func(i, j int) bool {
		if len(cands[i].name) != len(cands[j].name) {
			return len(cands[i].name) > len(cands[j].name)
		}
		return cands[i].uid < cands[j].uid
	})

	var mentions []protocol.TMention
	for i := 0; i < len(text); {
		if text[i] != '@' {
			i++
			continue
		}
		rest := text[i+1:]
		matched := false
		for _, cand := range cands {
			if len(rest) < len(cand.name) || !strings.EqualFold(rest[:len(cand.name)], cand.name) {
				continue
			}
			if next, _ := utf8.DecodeRuneInString(rest[len(cand.name):]); next != utf8.RuneError && (unicode.IsLetter(next) || unicode.IsDigit(next)) {
				continue
			}
			end := i + 1 + len(cand.name)
			mentions = append(mentions, protocol.TMention{
				UID:  cand.uid,
				Pos:  utf16Len(text[:i]),
				Len:  utf16Len(text[i:end]),
				Type: protocol.MentionEach,
			})
			i = end
			matched = true
			break
		}
		if !matched {
			i++
		}
	}
	return mentions
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		n += len(utf16.Encode([]rune{r}))
	}
	return n
}
