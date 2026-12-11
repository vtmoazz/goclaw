package protocol

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"
)

// IsAudioFile reports whether path looks like an audio clip that Zalo can
// play as a voice message.
func IsAudioFile(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".m4a", ".aac", ".mp3", ".ogg", ".opus", ".wav":
		return true
	}
	return false
}

// voiceParams builds the forward request that shows an uploaded clip as a
// voice message (msgType 3) instead of a file attachment.
func voiceParams(sess *Session, threadID string, threadType ThreadType, voiceURL string, size int) (map[string]any, error) {
	info, err := json.Marshal(map[string]any{"voiceUrl": voiceURL, "m4aUrl": voiceURL, "fileSize": size})
	if err != nil {
		return nil, err
	}
	params := map[string]any{
		"ttl":      0,
		"zsource":  -1,
		"msgType":  3,
		"clientId": fmt.Sprint(time.Now().UnixMilli()),
		"msgInfo":  string(info),
		"imei":     sess.IMEI,
	}
	if threadType == ThreadTypeGroup {
		params["grid"] = threadID
		params["visibility"] = 0
	} else {
		params["toId"] = threadID
	}
	return params, nil
}

// SendVoice sends an uploaded audio file (see UploadFile) as a voice message.
func SendVoice(ctx context.Context, sess *Session, threadID string, threadType ThreadType, upload *FileUploadResult) (string, error) {
	if upload == nil || upload.FileURL == "" {
		return "", fmt.Errorf("zalo_personal: voice upload has no file URL")
	}
	fileURL := getServiceURL(sess, "file")
	if fileURL == "" {
		return "", fmt.Errorf("zalo_personal: no file service URL")
	}
	params, err := voiceParams(sess, threadID, threadType, upload.FileURL, upload.TotalSize)
	if err != nil {
		return "", err
	}
	encData, err := encryptPayload(sess, params)
	if err != nil {
		return "", fmt.Errorf("zalo_personal: encrypt voice params: %w", err)
	}
	path := "/api/message/forward"
	if threadType == ThreadTypeGroup {
		path = "/api/group/forward"
	}
	sendURL := makeURL(sess, fileURL+path, nil, true)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sendURL, buildFormBody(map[string]string{"params": encData}))
	if err != nil {
		return "", err
	}
	setDefaultHeaders(req, sess)

	resp, err := sess.Client.Do(req)
	if err != nil {
		return "", fmt.Errorf("zalo_personal: send voice: %w", err)
	}
	defer resp.Body.Close()

	var envelope Response[*string]
	if err := readJSON(resp, &envelope); err != nil {
		return "", fmt.Errorf("zalo_personal: parse voice response: %w", err)
	}
	if envelope.ErrorCode != 0 {
		return "", fmt.Errorf("zalo_personal: voice send error code %d: %s", envelope.ErrorCode, envelope.ErrorMessage)
	}
	if envelope.Data == nil {
		return "", nil
	}
	plain, err := decryptDataField(sess, *envelope.Data)
	if err != nil {
		return "", fmt.Errorf("zalo_personal: decrypt voice response: %w", err)
	}
	var result struct {
		MsgID json.Number `json:"msgId"`
	}
	if err := json.Unmarshal(plain, &result); err != nil {
		return "", fmt.Errorf("zalo_personal: parse voice result: %w", err)
	}
	return result.MsgID.String(), nil
}
