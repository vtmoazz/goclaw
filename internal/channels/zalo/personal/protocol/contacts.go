package protocol

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strings"
)

// FriendInfo is a minimal friend/contact record for the picker UI.
type FriendInfo struct {
	UserID      string `json:"userId"`
	DisplayName string `json:"displayName"`
	ZaloName    string `json:"zaloName,omitempty"`
	Avatar      string `json:"avatar,omitempty"`
}

// GroupListInfo is a minimal group record for the picker UI.
type GroupListInfo struct {
	GroupID     string `json:"groupId"`
	Name        string `json:"name"`
	Avatar      string `json:"avatar,omitempty"`
	TotalMember int    `json:"totalMember"`
}

// FetchFriends fetches the authenticated user's friend list from Zalo.
func FetchFriends(ctx context.Context, sess *Session) ([]FriendInfo, error) {
	baseURL := getServiceURL(sess, "profile")
	if baseURL == "" {
		return nil, fmt.Errorf("zalo_personal: no profile service URL")
	}

	payload := map[string]any{
		"page":        1,
		"count":       20000,
		"incInvalid":  1,
		"avatar_size": 120,
		"actiontime":  0,
		"imei":        sess.IMEI,
	}

	encData, err := encryptPayload(sess, payload)
	if err != nil {
		return nil, fmt.Errorf("zalo_personal: encrypt friends payload: %w", err)
	}

	reqURL := makeURL(sess, baseURL+"/api/social/friend/getfriends",
		map[string]any{"params": encData}, true)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	setDefaultHeaders(req, sess)

	resp, err := sess.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("zalo_personal: fetch friends: %w", err)
	}
	defer resp.Body.Close()

	// Response envelope: {"error_code":0, "data":"<encrypted_base64>"}
	var envelope Response[*string]
	if err := readJSON(resp, &envelope); err != nil {
		return nil, fmt.Errorf("zalo_personal: parse friends response: %w", err)
	}
	if envelope.ErrorCode != 0 {
		return nil, fmt.Errorf("zalo_personal: friends error code %d: %s", envelope.ErrorCode, envelope.ErrorMessage)
	}
	if envelope.Data == nil {
		return nil, fmt.Errorf("zalo_personal: empty friends data")
	}

	plain, err := decryptDataField(sess, *envelope.Data)
	if err != nil {
		return nil, fmt.Errorf("zalo_personal: decrypt friends: %w", err)
	}

	var friends []FriendInfo
	if err := json.Unmarshal(plain, &friends); err != nil {
		return nil, fmt.Errorf("zalo_personal: parse friends list: %w", err)
	}
	return friends, nil
}

// FetchGroups fetches the authenticated user's group list from Zalo (two-step).
func FetchGroups(ctx context.Context, sess *Session) ([]GroupListInfo, error) {
	// Step 1: Get group IDs from group_poll service
	gridVerMap, err := fetchGroupIDs(ctx, sess)
	if err != nil {
		return nil, err
	}
	if len(gridVerMap) == 0 {
		return nil, nil
	}

	// Step 2: Get group details in batches (Zalo rejects large payloads)
	const batchSize = 50
	ids := make([]string, 0, len(gridVerMap))
	for id := range gridVerMap {
		ids = append(ids, id)
	}

	var allGroups []GroupListInfo
	for i := 0; i < len(ids); i += batchSize {
		end := min(i+batchSize, len(ids))
		batch := make(map[string]string, end-i)
		for _, id := range ids[i:end] {
			batch[id] = gridVerMap[id]
		}
		groups, err := fetchGroupDetails(ctx, sess, batch)
		if err != nil {
			return nil, err
		}
		allGroups = append(allGroups, groups...)
	}

	sort.Slice(allGroups, func(i, j int) bool { return allGroups[i].Name < allGroups[j].Name })
	return allGroups, nil
}

// fetchGroupIDs gets group ID -> version map from group_poll service.
func fetchGroupIDs(ctx context.Context, sess *Session) (map[string]string, error) {
	baseURL := getServiceURL(sess, "group_poll")
	if baseURL == "" {
		return nil, fmt.Errorf("zalo_personal: no group_poll service URL")
	}

	reqURL := makeURL(sess, baseURL+"/api/group/getlg/v4", nil, true)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	setDefaultHeaders(req, sess)

	resp, err := sess.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("zalo_personal: fetch group IDs: %w", err)
	}
	defer resp.Body.Close()

	var envelope Response[*string]
	if err := readJSON(resp, &envelope); err != nil {
		return nil, fmt.Errorf("zalo_personal: parse group IDs response: %w", err)
	}
	if envelope.ErrorCode != 0 {
		return nil, fmt.Errorf("zalo_personal: group IDs error code %d: %s", envelope.ErrorCode, envelope.ErrorMessage)
	}
	if envelope.Data == nil {
		return nil, nil
	}

	plain, err := decryptDataField(sess, *envelope.Data)
	if err != nil {
		return nil, fmt.Errorf("zalo_personal: decrypt group IDs: %w", err)
	}
	var result struct {
		GridVerMap map[string]string `json:"gridVerMap"`
	}
	if err := json.Unmarshal(plain, &result); err != nil {
		return nil, fmt.Errorf("zalo_personal: parse group IDs: %w", err)
	}
	return result.GridVerMap, nil
}

// fetchGroupDetails gets group info for given group IDs.
func fetchGroupDetails(ctx context.Context, sess *Session, gridVerMap map[string]string) ([]GroupListInfo, error) {
	ids := make([]string, 0, len(gridVerMap))
	for id := range gridVerMap {
		ids = append(ids, id)
	}
	infoMap, err := fetchGroupInfoMap(ctx, sess, ids)
	if err != nil {
		return nil, err
	}
	groups := make([]GroupListInfo, 0, len(infoMap))
	for id, info := range infoMap {
		groups = append(groups, GroupListInfo{
			GroupID:     id,
			Name:        info.Name,
			Avatar:      info.Avatar,
			TotalMember: info.TotalMember,
		})
	}
	return groups, nil
}

// GroupMember is one current member of a Zalo group.
type GroupMember struct {
	UserID      string `json:"id"`
	DisplayName string `json:"dName"`
	ZaloName    string `json:"zaloName,omitempty"`
}

// FetchGroupMembers returns the current members of one group with their names.
// Zalo often leaves currentMems empty, so member IDs come from memVerList
// (entries "<uid>_<version>") or memberIds, and names from the group members
// profile endpoint.
func FetchGroupMembers(ctx context.Context, sess *Session, groupID string) ([]GroupMember, error) {
	infoMap, err := fetchGroupInfoMap(ctx, sess, []string{groupID})
	if err != nil {
		return nil, err
	}
	info := infoMap[groupID]
	// currentMems can list only part of a group, so look up the profile of
	// every other member ID the group info carries.
	members := append([]GroupMember(nil), info.CurrentMems...)
	missing := missingMemberUIDs(info)
	if len(missing) > 0 {
		profiles, err := fetchMemberProfiles(ctx, sess, missing)
		if err != nil && len(members) == 0 {
			return nil, err
		}
		members = append(members, profiles...)
	}
	slog.Info("zalo_personal: group member sources", "group_id", groupID,
		"total", info.TotalMember, "current_mems", len(info.CurrentMems),
		"member_ids", len(missing)+len(info.CurrentMems), "profiles_looked_up", len(missing), "members", len(members))
	return members, nil
}

// missingMemberUIDs lists member IDs from memVerList and memberIds that
// currentMems does not already cover.
func missingMemberUIDs(info groupInfo) []string {
	have := make(map[string]bool, len(info.CurrentMems))
	for _, m := range info.CurrentMems {
		have[m.UserID] = true
	}
	var out []string
	for _, uid := range append(memberUIDs(groupInfo{MemVerList: info.MemVerList}), memberUIDs(groupInfo{MemberIDs: info.MemberIDs})...) {
		if !have[uid] {
			have[uid] = true
			out = append(out, uid)
		}
	}
	return out
}

type groupInfo struct {
	Name        string        `json:"name"`
	Avatar      string        `json:"avt"`
	TotalMember int           `json:"totalMember"`
	CurrentMems []GroupMember `json:"currentMems"`
	MemVerList  []string      `json:"memVerList"`
	MemberIDs   []string      `json:"memberIds"`
}

// memberUIDs lists member user IDs from memVerList, falling back to memberIds.
func memberUIDs(info groupInfo) []string {
	src := info.MemVerList
	if len(src) == 0 {
		src = info.MemberIDs
	}
	uids := make([]string, 0, len(src))
	for _, v := range src {
		if i := strings.LastIndex(v, "_"); i > 0 {
			v = v[:i]
		}
		if v != "" {
			uids = append(uids, v)
		}
	}
	return uids
}

// fetchMemberProfiles gets display names for group member IDs from the
// profile service (GET /api/social/group/members).
func fetchMemberProfiles(ctx context.Context, sess *Session, uids []string) ([]GroupMember, error) {
	baseURL := getServiceURL(sess, "profile")
	if baseURL == "" {
		return nil, fmt.Errorf("zalo_personal: no profile service URL")
	}
	versioned := make([]string, len(uids))
	for i, uid := range uids {
		versioned[i] = uid + "_0"
	}
	encData, err := encryptPayload(sess, map[string]any{"friend_pversion_map": versioned})
	if err != nil {
		return nil, fmt.Errorf("zalo_personal: encrypt group members payload: %w", err)
	}
	reqURL := makeURL(sess, baseURL+"/api/social/group/members", map[string]any{"params": encData}, true)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	setDefaultHeaders(req, sess)

	resp, err := sess.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("zalo_personal: fetch group members: %w", err)
	}
	defer resp.Body.Close()

	var envelope Response[*string]
	if err := readJSON(resp, &envelope); err != nil {
		return nil, fmt.Errorf("zalo_personal: parse group members response: %w", err)
	}
	if envelope.ErrorCode != 0 {
		return nil, fmt.Errorf("zalo_personal: group members error code %d: %s", envelope.ErrorCode, envelope.ErrorMessage)
	}
	if envelope.Data == nil {
		return nil, nil
	}
	plain, err := decryptDataField(sess, *envelope.Data)
	if err != nil {
		return nil, fmt.Errorf("zalo_personal: decrypt group members: %w", err)
	}
	return parseMemberProfiles(plain)
}

// parseMemberProfiles reads {"profiles": {key: {id, displayName, zaloName}}}.
// The map key may be "<uid>" or "<uid>_0", so the uid comes from the profile
// id when present.
func parseMemberProfiles(plain []byte) ([]GroupMember, error) {
	var result struct {
		Profiles map[string]struct {
			ID          string `json:"id"`
			DisplayName string `json:"displayName"`
			ZaloName    string `json:"zaloName"`
		} `json:"profiles"`
	}
	if err := json.Unmarshal(plain, &result); err != nil {
		return nil, fmt.Errorf("zalo_personal: parse group members: %w", err)
	}
	members := make([]GroupMember, 0, len(result.Profiles))
	for key, p := range result.Profiles {
		uid := p.ID
		if uid == "" {
			uid = strings.TrimSuffix(key, "_0")
		}
		members = append(members, GroupMember{UserID: uid, DisplayName: p.DisplayName, ZaloName: p.ZaloName})
	}
	sort.Slice(members, func(i, j int) bool { return members[i].UserID < members[j].UserID })
	return members, nil
}

// fetchGroupInfoMap calls getmg-v2 for the given group IDs.
func fetchGroupInfoMap(ctx context.Context, sess *Session, groupIDs []string) (map[string]groupInfo, error) {
	baseURL := getServiceURL(sess, "group")
	if baseURL == "" {
		return nil, fmt.Errorf("zalo_personal: no group service URL")
	}

	// Build payload with version 0 to force full data retrieval.
	// Passing the actual version causes the server to return the group
	// in "unchangedsGroup" with no info in "gridInfoMap".
	zeroVerMap := make(map[string]int, len(groupIDs))
	for _, id := range groupIDs {
		zeroVerMap[id] = 0
	}
	gridVerJSON, err := json.Marshal(zeroVerMap)
	if err != nil {
		return nil, err
	}

	payload := map[string]any{
		"gridVerMap": string(gridVerJSON),
	}

	encData, err := encryptPayload(sess, payload)
	if err != nil {
		return nil, fmt.Errorf("zalo_personal: encrypt group details payload: %w", err)
	}

	reqURL := makeURL(sess, baseURL+"/api/group/getmg-v2", nil, true)

	form := buildFormBody(map[string]string{"params": encData})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, reqURL, form)
	if err != nil {
		return nil, err
	}
	setDefaultHeaders(req, sess)

	resp, err := sess.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("zalo_personal: fetch group details: %w", err)
	}
	defer resp.Body.Close()

	var envelope Response[*string]
	if err := readJSON(resp, &envelope); err != nil {
		return nil, fmt.Errorf("zalo_personal: parse group details response: %w", err)
	}
	if envelope.ErrorCode != 0 {
		return nil, fmt.Errorf("zalo_personal: group details error code %d: %s", envelope.ErrorCode, envelope.ErrorMessage)
	}
	if envelope.Data == nil {
		return nil, nil
	}

	plain, err := decryptDataField(sess, *envelope.Data)
	if err != nil {
		return nil, fmt.Errorf("zalo_personal: decrypt group details: %w", err)
	}
	var result struct {
		GridInfoMap map[string]groupInfo `json:"gridInfoMap"`
	}
	if err := json.Unmarshal(plain, &result); err != nil {
		return nil, fmt.Errorf("zalo_personal: parse group details: %w", err)
	}
	return result.GridInfoMap, nil
}

// decryptDataField decrypts an encrypted base64 data string from Zalo API response.
// The decrypted payload is itself a Response envelope: {"error_code":0, "data":...},
// so this function unwraps the inner envelope and returns the raw data field.
func decryptDataField(sess *Session, data string) ([]byte, error) {
	key := SecretKey(sess.SecretKey).Bytes()
	if key == nil {
		return nil, fmt.Errorf("zalo_personal: invalid session secret key")
	}
	unescaped, err := url.PathUnescape(data)
	if err != nil {
		return nil, err
	}
	plain, err := DecodeAESCBC(key, unescaped)
	if err != nil {
		return nil, err
	}

	// Unwrap inner response envelope
	var inner Response[json.RawMessage]
	if err := json.Unmarshal(plain, &inner); err != nil {
		return nil, fmt.Errorf("zalo_personal: unwrap inner response: %w", err)
	}
	if inner.ErrorCode != 0 {
		return nil, fmt.Errorf("zalo_personal: inner error code %d: %s", inner.ErrorCode, inner.ErrorMessage)
	}
	return inner.Data, nil
}
