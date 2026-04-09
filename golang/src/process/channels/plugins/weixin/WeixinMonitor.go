/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package weixin

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/md5"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	channels "ditto-golang/src/process/channels"
)

// ==================== Public types ====================

// WeixinChatResponse mirrors src/process/channels/plugins/weixin/WeixinMonitor.ts
// WeixinChatResponse.
type WeixinChatResponse struct {
	Text         *string                       `json:"text,omitempty"`
	MediaActions []channels.ChannelMediaAction `json:"mediaActions,omitempty"`
}

// WeixinAgent mirrors src/process/channels/plugins/weixin/WeixinMonitor.ts
// WeixinAgent.
type WeixinAgent interface {
	Chat(req WeixinChatRequest) (WeixinChatResponse, error)
}

// MonitorOptions mirrors src/process/channels/plugins/weixin/WeixinMonitor.ts
// MonitorOptions.
type MonitorOptions struct {
	BaseURL     string           `json:"baseUrl"`
	Token       string           `json:"token"`
	AccountID   string           `json:"accountId"`
	DataDir     string           `json:"dataDir"`
	Agent       WeixinAgent      `json:"-"`
	AbortSignal context.Context  `json:"-"`
	Log         func(msg string) `json:"-"`
}

// ==================== Utilities ====================

func formatError(err error) string {
	if err == nil {
		return ""
	}

	cause := errors.Unwrap(err)
	if cause != nil {
		return fmt.Sprintf("%s: %v", err.Error(), cause)
	}

	return err.Error()
}

func stringifyLogValue(value any) string {
	data, err := json.Marshal(value)
	if err == nil {
		return string(data)
	}

	return fmt.Sprintf("%v", value)
}

func summarizeUploadURLResponse(data any) string {
	record, ok := weixinMonitorToRecord(data)
	if !ok {
		return stringifyLogValue(data)
	}

	keys := make([]string, 0, len(record))
	for key := range record {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	var uploadFullURLType any
	var uploadFullURLPreview any

	if raw, exists := record["upload_full_url"]; exists {
		switch typed := raw.(type) {
		case string:
			uploadFullURLType = "string"
			if len(typed) > 160 {
				uploadFullURLPreview = typed[:160]
			} else {
				uploadFullURLPreview = typed
			}
		default:
			uploadFullURLType = fmt.Sprintf("%T", raw)
			uploadFullURLPreview = raw
		}
	}

	summary := map[string]any{
		"keys":                    keys,
		"ret":                     record["ret"],
		"errcode":                 record["errcode"],
		"errmsg":                  record["errmsg"],
		"msg":                     record["msg"],
		"message":                 record["message"],
		"upload_full_url_type":    uploadFullURLType,
		"upload_full_url_preview": uploadFullURLPreview,
	}

	return stringifyLogValue(summary)
}

// ==================== Constants ====================

const (
	LONG_POLL_TIMEOUT_MS     int64  = 35_000
	API_TIMEOUT_MS           int64  = 15_000
	RETRY_DELAY_MS           int64  = 2_000
	BACKOFF_DELAY_MS         int64  = 30_000
	MAX_CONSECUTIVE_FAILURES        = 3
	UPLOAD_MAX_RETRIES              = 3
	TEXT_ITEM_TYPE                  = 1
	IMAGE_ITEM_TYPE                 = 2
	VOICE_ITEM_TYPE                 = 3
	FILE_ITEM_TYPE                  = 4
	CDN_BASE_URL             string = "https://novac2c.cdn.weixin.qq.com/c2c"
	UPLOADS_TTL_MS           int64  = 72 * 60 * 60 * 1000
	UPLOADS_MAX_BYTES        int64  = 200 * 1024 * 1024
)

// ==================== Internal API types ====================

type getUpdatesResp struct {
	Ret                *int64             `json:"ret,omitempty"`
	ErrCode            *int64             `json:"errcode,omitempty"`
	ErrMsg             *string            `json:"errmsg,omitempty"`
	Msgs               []weixinRawMessage `json:"msgs,omitempty"`
	GetUpdatesBuf      *string            `json:"get_updates_buf,omitempty"`
	LongPollingTimeout *int64             `json:"longpolling_timeout_ms,omitempty"`
}

type weixinMediaTransport struct {
	EncryptQueryParam *string `json:"encrypt_query_param,omitempty"`
	AESKey            *string `json:"aes_key,omitempty"`
}

type weixinMediaData struct {
	Media    *weixinMediaTransport `json:"media,omitempty"`
	AESKey   *string               `json:"aeskey,omitempty"`
	FileName *string               `json:"file_name,omitempty"`
}

type weixinTextItem struct {
	Text *string `json:"text,omitempty"`
}

type weixinVoiceItem struct {
	Text *string `json:"text,omitempty"`
}

type weixinRawItem struct {
	Type      *int             `json:"type,omitempty"`
	TextItem  *weixinTextItem  `json:"text_item,omitempty"`
	VoiceItem *weixinVoiceItem `json:"voice_item,omitempty"`
	ImageItem *weixinMediaData `json:"image_item,omitempty"`
	FileItem  *weixinMediaData `json:"file_item,omitempty"`
}

type weixinRawMessage struct {
	FromUserID   *string         `json:"from_user_id,omitempty"`
	ContextToken *string         `json:"context_token,omitempty"`
	MsgID        *string         `json:"msg_id,omitempty"`
	ItemList     []weixinRawItem `json:"item_list,omitempty"`
}

type getUploadURLResp struct {
	UploadParam   *string `json:"upload_param,omitempty"`
	UploadFullURL *string `json:"upload_full_url,omitempty"`
}

type uploadedWeixinMedia struct {
	ItemType                    int
	FileName                    string
	RawSize                     int64
	CiphertextSize              int
	AESKeyForMessage            string
	DownloadEncryptedQueryParam string
}

type weixinUploadURLResult struct {
	UploadFullURL *string
	UploadParam   *string
}

type sniffedAttachment struct {
	Ext  string
	Kind string
}

type weixinUploadFile struct {
	Path  string
	Mtime int64
	Size  int64
}

type weixinTypingManager interface {
	StartTyping(conversationID string, contextToken *string) (func() error, error)
}

type weixinTypingManagerOptions struct {
	BaseURL     string
	Token       string
	WechatUin   string
	AbortSignal context.Context
	Log         func(msg string)
}

type weixinNoopTypingManager struct{}

// TODO(refactor-go): Replace this placeholder with the real TypingManager from
// golang/src/process/channels/plugins/weixin/WeixinTyping.go once that file is
// migrated.
func newWeixinTypingManager(_ weixinTypingManagerOptions) weixinTypingManager {
	return weixinNoopTypingManager{}
}

func (weixinNoopTypingManager) StartTyping(_ string, _ *string) (func() error, error) {
	return func() error { return nil }, nil
}

// TODO(refactor-go): Replace this placeholder with the real i18n service once
// the Go mirror of @process/services/i18n exists.
func weixinMonitorI18nT(key string, params map[string]string) string {
	if key == "settings.channels.mediaSendFailed" {
		return fmt.Sprintf("Media send failed: %s", params["name"])
	}

	return key
}

var weixinUnsafeNameRe = regexp.MustCompile(`[^a-zA-Z0-9._-]`)

// ==================== HTTP ====================

func apiPost[T any](
	baseURL string,
	endpoint string,
	bodyObj any,
	token string,
	wechatUin string,
	timeoutMs int64,
	signal context.Context,
) (T, error) {
	var zero T

	urlText := strings.TrimRight(baseURL, "/") + "/" + endpoint
	body, err := json.Marshal(bodyObj)
	if err != nil {
		return zero, err
	}

	parent := context.Background()
	if signal != nil {
		parent = signal
	}

	requestCtx, cancel := context.WithTimeout(parent, time.Duration(timeoutMs)*time.Millisecond)
	defer cancel()

	req, err := http.NewRequestWithContext(requestCtx, http.MethodPost, urlText, bytes.NewReader(body))
	if err != nil {
		return zero, err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("AuthorizationType", "ilink_bot_token")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Length", strconv.Itoa(len(body)))
	req.Header.Set("X-WECHAT-UIN", wechatUin)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return zero, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return zero, fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return zero, err
	}

	var parsed T
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return zero, err
	}

	return parsed, nil
}

// ==================== API calls ====================

func callGetUpdates(
	baseURL string,
	token string,
	wechatUin string,
	buf string,
	signal context.Context,
) (getUpdatesResp, error) {
	return apiPost[getUpdatesResp](
		baseURL,
		"ilink/bot/getupdates",
		map[string]any{
			"get_updates_buf": buf,
			"base_info":       map[string]any{},
		},
		token,
		wechatUin,
		LONG_POLL_TIMEOUT_MS,
		signal,
	)
}

func callSendMessage(
	baseURL string,
	token string,
	wechatUin string,
	toUserID string,
	text string,
	contextToken *string,
) error {
	clientID, err := weixinRandomUUID()
	if err != nil {
		return err
	}

	message := map[string]any{
		"to_user_id":    toUserID,
		"client_id":     clientID,
		"message_type":  2,
		"message_state": 2,
		"item_list": []map[string]any{
			{
				"type": TEXT_ITEM_TYPE,
				"text_item": map[string]any{
					"text": text,
				},
			},
		},
	}
	if contextToken != nil {
		message["context_token"] = *contextToken
	}

	_, err = apiPost[map[string]any](
		baseURL,
		"ilink/bot/sendmessage",
		map[string]any{
			"msg":       message,
			"base_info": map[string]any{},
		},
		token,
		wechatUin,
		API_TIMEOUT_MS,
		nil,
	)
	return err
}

func getWeixinUploadMediaType(action channels.ChannelMediaAction) int {
	if action.Type == channels.ChannelMediaActionTypeImage {
		return 1
	}

	return 3
}

func getWeixinSendItemType(action channels.ChannelMediaAction) int {
	if action.Type == channels.ChannelMediaActionTypeImage {
		return IMAGE_ITEM_TYPE
	}

	return FILE_ITEM_TYPE
}

func getAESECBPaddedSize(size int64) int64 {
	return ((size + 1 + 15) / 16) * 16
}

func encryptAESECB(buffer []byte, key []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}

	padded := weixinPKCS7Pad(buffer, block.BlockSize())
	encrypted := make([]byte, len(padded))
	for offset := 0; offset < len(padded); offset += block.BlockSize() {
		block.Encrypt(encrypted[offset:offset+block.BlockSize()], padded[offset:offset+block.BlockSize()])
	}

	return encrypted, nil
}

func decryptAESECB(buffer []byte, key []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}

	if len(buffer)%block.BlockSize() != 0 {
		return nil, fmt.Errorf("ciphertext is not a multiple of the AES block size")
	}

	decrypted := make([]byte, len(buffer))
	for offset := 0; offset < len(buffer); offset += block.BlockSize() {
		block.Decrypt(decrypted[offset:offset+block.BlockSize()], buffer[offset:offset+block.BlockSize()])
	}

	return weixinPKCS7Unpad(decrypted, block.BlockSize())
}

func callGetUploadURL(
	baseURL string,
	token string,
	wechatUin string,
	toUserID string,
	action channels.ChannelMediaAction,
	fileData []byte,
	aesKeyHex string,
	fileKey string,
	log func(msg string),
) (weixinUploadURLResult, error) {
	data, err := apiPost[getUploadURLResp](
		baseURL,
		"ilink/bot/getuploadurl",
		map[string]any{
			"filekey":       fileKey,
			"media_type":    getWeixinUploadMediaType(action),
			"to_user_id":    toUserID,
			"rawsize":       len(fileData),
			"rawfilemd5":    fmt.Sprintf("%x", md5.Sum(fileData)),
			"filesize":      getAESECBPaddedSize(int64(len(fileData))),
			"no_need_thumb": true,
			"aeskey":        aesKeyHex,
			"base_info":     map[string]any{},
		},
		token,
		wechatUin,
		API_TIMEOUT_MS,
		nil,
	)
	if err != nil {
		return weixinUploadURLResult{}, err
	}

	uploadParam := strings.TrimSpace(weixinStringValue(data.UploadParam))
	uploadURL := strings.TrimSpace(weixinStringValue(data.UploadFullURL))
	if uploadURL == "" && uploadParam == "" {
		if log != nil {
			log(
				fmt.Sprintf(
					"[weixin] getuploadurl missing upload url for %s: %s metadata=%s",
					toUserID,
					summarizeUploadURLResponse(data),
					stringifyLogValue(map[string]any{
						"type":     action.Type,
						"fileName": weixinMediaFileName(action),
						"path":     action.Path,
						"size":     len(fileData),
					}),
				),
			)
		}

		return weixinUploadURLResult{}, errors.New("getuploadurl missing upload url")
	}

	result := weixinUploadURLResult{}
	if uploadURL != "" {
		result.UploadFullURL = weixinStringPtr(uploadURL)
	}
	if uploadParam != "" {
		result.UploadParam = weixinStringPtr(uploadParam)
	}
	return result, nil
}

func buildCDNUploadURL(uploadParam string, fileKey string) string {
	return fmt.Sprintf(
		"%s/upload?encrypted_query_param=%s&filekey=%s",
		CDN_BASE_URL,
		url.QueryEscape(uploadParam),
		url.QueryEscape(fileKey),
	)
}

func uploadBufferToCDN(
	fileData []byte,
	upload weixinUploadURLResult,
	fileKey string,
	aesKey []byte,
	log func(msg string),
) (string, int, error) {
	ciphertext, err := encryptAESECB(fileData, aesKey)
	if err != nil {
		return "", 0, err
	}

	trimmedUploadFullURL := strings.TrimSpace(weixinStringValue(upload.UploadFullURL))

	uploadURL := ""
	switch {
	case trimmedUploadFullURL != "":
		uploadURL = trimmedUploadFullURL
	case upload.UploadParam != nil && strings.TrimSpace(*upload.UploadParam) != "":
		uploadURL = buildCDNUploadURL(strings.TrimSpace(*upload.UploadParam), fileKey)
	}

	if uploadURL == "" {
		return "", 0, errors.New("CDN upload URL missing")
	}

	var lastError error
	for attempt := 1; attempt <= UPLOAD_MAX_RETRIES; attempt++ {
		downloadEncryptedQueryParam, ciphertextSize, err := func() (string, int, error) {
			requestCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			req, err := http.NewRequestWithContext(requestCtx, http.MethodPost, uploadURL, bytes.NewReader(ciphertext))
			if err != nil {
				return "", 0, err
			}
			req.Header.Set("Content-Type", "application/octet-stream")

			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				return "", 0, err
			}
			defer resp.Body.Close()

			errorHeader := strings.TrimSpace(resp.Header.Get("x-error-message"))
			downloadEncryptedQueryParam := strings.TrimSpace(resp.Header.Get("x-encrypted-param"))

			if resp.StatusCode >= 400 && resp.StatusCode < 500 {
				return "", 0, fmt.Errorf("CDN upload client error %d: %s", resp.StatusCode, weixinDefaultString(errorHeader, "no error message"))
			}
			if resp.StatusCode != 200 {
				return "", 0, fmt.Errorf("CDN upload server error %d: %s", resp.StatusCode, weixinDefaultString(errorHeader, "no error message"))
			}
			if downloadEncryptedQueryParam == "" {
				return "", 0, errors.New("CDN upload response missing x-encrypted-param header")
			}

			return downloadEncryptedQueryParam, len(ciphertext), nil
		}()
		if err == nil {
			return downloadEncryptedQueryParam, ciphertextSize, nil
		}

		lastError = err
		if strings.Contains(err.Error(), "client error") {
			return "", 0, err
		}

		if log != nil {
			if attempt < UPLOAD_MAX_RETRIES {
				log(fmt.Sprintf("[weixin] CDN upload attempt %d failed for %s, retrying: %s", attempt, fileKey, err.Error()))
			} else {
				log(fmt.Sprintf("[weixin] CDN upload failed for %s after %d attempts: %s", fileKey, UPLOAD_MAX_RETRIES, err.Error()))
			}
		}
	}

	if lastError == nil {
		lastError = errors.New("CDN upload failed")
	}

	return "", 0, lastError
}

func uploadMediaAction(
	baseURL string,
	token string,
	wechatUin string,
	toUserID string,
	action channels.ChannelMediaAction,
	log func(msg string),
) (uploadedWeixinMedia, error) {
	stats, err := os.Stat(action.Path)
	if err != nil {
		return uploadedWeixinMedia{}, err
	}
	if !stats.Mode().IsRegular() {
		return uploadedWeixinMedia{}, fmt.Errorf("not a file: %s", action.Path)
	}
	if stats.Size() > UPLOADS_MAX_BYTES {
		return uploadedWeixinMedia{}, fmt.Errorf("file too large: %d", stats.Size())
	}

	fileData, err := os.ReadFile(action.Path)
	if err != nil {
		return uploadedWeixinMedia{}, err
	}

	aesKey, err := weixinRandomBytes(16)
	if err != nil {
		return uploadedWeixinMedia{}, err
	}
	aesKeyHex := hex.EncodeToString(aesKey)

	fileKeyBytes, err := weixinRandomBytes(16)
	if err != nil {
		return uploadedWeixinMedia{}, err
	}
	fileKey := hex.EncodeToString(fileKeyBytes)

	upload, err := callGetUploadURL(baseURL, token, wechatUin, toUserID, action, fileData, aesKeyHex, fileKey, log)
	if err != nil {
		return uploadedWeixinMedia{}, err
	}

	downloadEncryptedQueryParam, ciphertextSize, err := uploadBufferToCDN(fileData, upload, fileKey, aesKey, log)
	if err != nil {
		return uploadedWeixinMedia{}, err
	}

	return uploadedWeixinMedia{
		ItemType:                    getWeixinSendItemType(action),
		FileName:                    weixinMediaFileName(action),
		RawSize:                     int64(len(fileData)),
		CiphertextSize:              ciphertextSize,
		AESKeyForMessage:            base64.StdEncoding.EncodeToString([]byte(aesKeyHex)),
		DownloadEncryptedQueryParam: downloadEncryptedQueryParam,
	}, nil
}

func callSendMediaMessage(
	baseURL string,
	token string,
	wechatUin string,
	toUserID string,
	media uploadedWeixinMedia,
	contextToken *string,
) error {
	var item map[string]any

	if media.ItemType == IMAGE_ITEM_TYPE {
		item = map[string]any{
			"type": IMAGE_ITEM_TYPE,
			"image_item": map[string]any{
				"media": map[string]any{
					"encrypt_query_param": media.DownloadEncryptedQueryParam,
					"aes_key":             media.AESKeyForMessage,
					"encrypt_type":        1,
				},
				"mid_size": media.CiphertextSize,
			},
		}
	} else {
		item = map[string]any{
			"type": FILE_ITEM_TYPE,
			"file_item": map[string]any{
				"media": map[string]any{
					"encrypt_query_param": media.DownloadEncryptedQueryParam,
					"aes_key":             media.AESKeyForMessage,
					"encrypt_type":        1,
				},
				"file_name": media.FileName,
				"len":       strconv.FormatInt(media.RawSize, 10),
			},
		}
	}

	clientID, err := weixinRandomUUID()
	if err != nil {
		return err
	}

	message := map[string]any{
		"to_user_id":    toUserID,
		"client_id":     clientID,
		"message_type":  2,
		"message_state": 2,
		"item_list":     []map[string]any{item},
	}
	if contextToken != nil {
		message["context_token"] = *contextToken
	}

	_, err = apiPost[map[string]any](
		baseURL,
		"ilink/bot/sendmessage",
		map[string]any{
			"msg":       message,
			"base_info": map[string]any{},
		},
		token,
		wechatUin,
		API_TIMEOUT_MS,
		nil,
	)
	return err
}

// ==================== Buf persistence ====================

func getBufPath(dataDir string, accountID string) string {
	return filepath.Join(dataDir, "weixin-monitor", accountID+".buf")
}

func loadBuf(dataDir string, accountID string) string {
	content, err := os.ReadFile(getBufPath(dataDir, accountID))
	if err != nil {
		return ""
	}

	return string(content)
}

func saveBuf(dataDir string, accountID string, buf string) error {
	dir := filepath.Join(dataDir, "weixin-monitor")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	return os.WriteFile(getBufPath(dataDir, accountID), []byte(buf), 0o644)
}

// ==================== Attachment download ====================

func sniffExtAndKind(buf []byte) sniffedAttachment {
	if len(buf) >= 2 && buf[0] == 0xff && buf[1] == 0xd8 {
		return sniffedAttachment{Ext: ".jpg", Kind: "image"}
	}
	if len(buf) >= 4 && buf[0] == 0x89 && buf[1] == 0x50 && buf[2] == 0x4e && buf[3] == 0x47 {
		return sniffedAttachment{Ext: ".png", Kind: "image"}
	}
	if len(buf) >= 3 && buf[0] == 0x47 && buf[1] == 0x49 && buf[2] == 0x46 {
		return sniffedAttachment{Ext: ".gif", Kind: "image"}
	}
	if len(buf) >= 4 && buf[0] == 0x25 && buf[1] == 0x50 && buf[2] == 0x44 && buf[3] == 0x46 {
		return sniffedAttachment{Ext: ".pdf", Kind: "file"}
	}
	if len(buf) >= 2 && buf[0] == 0x50 && buf[1] == 0x4b {
		return sniffedAttachment{Ext: ".zip", Kind: "file"}
	}

	return sniffedAttachment{Ext: ".bin", Kind: "file"}
}

func downloadMediaItem(
	item weixinRawItem,
	msgID string,
	idx int,
	uploadsDir string,
) (WeixinAttachment, error) {
	itemData := item.ImageItem
	if itemData == nil {
		itemData = item.FileItem
	}
	if itemData == nil || itemData.Media == nil || itemData.Media.EncryptQueryParam == nil || *itemData.Media.EncryptQueryParam == "" {
		return WeixinAttachment{}, errors.New("missing encrypt_query_param")
	}

	var aesKey []byte
	if itemData.AESKey != nil && *itemData.AESKey != "" {
		decoded, err := hex.DecodeString(*itemData.AESKey)
		if err != nil {
			return WeixinAttachment{}, err
		}
		aesKey = decoded
	} else if itemData.Media.AESKey != nil && *itemData.Media.AESKey != "" {
		decoded, err := base64.StdEncoding.DecodeString(*itemData.Media.AESKey)
		if err == nil {
			switch len(decoded) {
			case 16:
				aesKey = decoded
			case 32:
				asciiHex, hexErr := hex.DecodeString(string(decoded))
				if hexErr == nil {
					aesKey = asciiHex
				}
			}
		}
	}

	cdnURL := fmt.Sprintf(
		"%s/download?encrypted_query_param=%s",
		CDN_BASE_URL,
		url.QueryEscape(*itemData.Media.EncryptQueryParam),
	)

	requestCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, cdnURL, nil)
	if err != nil {
		return WeixinAttachment{}, err
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return WeixinAttachment{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return WeixinAttachment{}, fmt.Errorf("CDN HTTP %d", resp.StatusCode)
	}

	rawBuf, err := io.ReadAll(resp.Body)
	if err != nil {
		return WeixinAttachment{}, err
	}
	if len(rawBuf) == 0 {
		return WeixinAttachment{}, errors.New("CDN returned empty data")
	}

	resultBuf := rawBuf
	if len(aesKey) > 0 {
		resultBuf, err = decryptAESECB(rawBuf, aesKey)
		if err != nil {
			return WeixinAttachment{}, err
		}
	}

	sniffed := sniffExtAndKind(resultBuf)

	declaredName := weixinStringValue(itemData.FileName)
	if declaredName == "" {
		if item.Type != nil && *item.Type == IMAGE_ITEM_TYPE {
			declaredName = "image"
		} else {
			declaredName = "file"
		}
	}

	safeName := weixinTruncateString(weixinUnsafeNameRe.ReplaceAllString(declaredName, "_"), 64)
	safeMsgID := weixinTruncateString(weixinUnsafeNameRe.ReplaceAllString(msgID, "_"), 48)
	fileName := fmt.Sprintf("%s-%d-%s%s", safeMsgID, idx, safeName, sniffed.Ext)
	filePath := filepath.Join(uploadsDir, fileName)

	if err := os.MkdirAll(uploadsDir, 0o755); err != nil {
		return WeixinAttachment{}, err
	}
	if err := os.WriteFile(filePath, resultBuf, 0o644); err != nil {
		return WeixinAttachment{}, err
	}

	return WeixinAttachment{
		Path: filePath,
		Kind: sniffed.Kind,
		Name: declaredName,
	}, nil
}

func cleanUploads(uploadsDir string) {
	entries, err := os.ReadDir(uploadsDir)
	if err != nil {
		return
	}

	now := time.Now().UnixMilli()
	totalBytes := int64(0)
	files := make([]weixinUploadFile, 0, len(entries))

	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}

		filePath := filepath.Join(uploadsDir, entry.Name())
		info, err := entry.Info()
		if err != nil {
			continue
		}

		mtime := info.ModTime().UnixMilli()
		if now-mtime > UPLOADS_TTL_MS {
			_ = os.Remove(filePath)
			continue
		}

		totalBytes += info.Size()
		files = append(files, weixinUploadFile{
			Path:  filePath,
			Mtime: mtime,
			Size:  info.Size(),
		})
	}

	sort.Slice(files, func(i int, j int) bool {
		return files[i].Mtime < files[j].Mtime
	})

	for _, file := range files {
		if totalBytes <= UPLOADS_MAX_BYTES {
			break
		}

		_ = os.Remove(file.Path)
		totalBytes -= file.Size
	}
}

// ==================== Monitor loop ====================

func sleep(ms int64, signal context.Context) error {
	timer := time.NewTimer(time.Duration(ms) * time.Millisecond)
	defer timer.Stop()

	if signal == nil {
		<-timer.C
		return nil
	}

	select {
	case <-timer.C:
		return nil
	case <-signal.Done():
		return errors.New("aborted")
	}
}

func runMonitor(
	baseURL string,
	token string,
	accountID string,
	dataDir string,
	agent WeixinAgent,
	wechatUin string,
	signal context.Context,
	log func(msg string),
) error {
	buf := loadBuf(dataDir, accountID)
	consecutiveFailures := 0
	typingMgr := newWeixinTypingManager(weixinTypingManagerOptions{
		BaseURL:     baseURL,
		Token:       token,
		WechatUin:   wechatUin,
		AbortSignal: signal,
		Log:         log,
	})

	for !weixinSignalAborted(signal) {
		err := func() error {
			resp, err := callGetUpdates(baseURL, token, wechatUin, buf, signal)
			if err != nil {
				return err
			}

			isAPIError := (resp.Ret != nil && *resp.Ret != 0) || (resp.ErrCode != nil && *resp.ErrCode != 0)
			if isAPIError {
				consecutiveFailures++
				log(
					fmt.Sprintf(
						"[weixin] getUpdates failed: ret=%s errcode=%s (%d/%d)",
						weixinInt64String(resp.Ret),
						weixinInt64String(resp.ErrCode),
						consecutiveFailures,
						MAX_CONSECUTIVE_FAILURES,
					),
				)

				if consecutiveFailures >= MAX_CONSECUTIVE_FAILURES {
					consecutiveFailures = 0
					return sleep(BACKOFF_DELAY_MS, signal)
				}

				return sleep(RETRY_DELAY_MS, signal)
			}

			consecutiveFailures = 0

			if resp.GetUpdatesBuf != nil {
				buf = *resp.GetUpdatesBuf
				if err := saveBuf(dataDir, accountID, buf); err != nil {
					return err
				}
			}

			for _, msg := range resp.Msgs {
				items := msg.ItemList

				var textItem *weixinRawItem
				voiceTextItems := make([]weixinRawItem, 0)
				mediaItems := make([]weixinRawItem, 0)

				for idx := range items {
					item := items[idx]
					if item.Type != nil && *item.Type == TEXT_ITEM_TYPE && textItem == nil {
						textItem = &items[idx]
					}
					if item.Type != nil && *item.Type == VOICE_ITEM_TYPE && item.VoiceItem != nil && item.VoiceItem.Text != nil {
						voiceTextItems = append(voiceTextItems, item)
					}
					if item.Type != nil && (*item.Type == IMAGE_ITEM_TYPE || *item.Type == FILE_ITEM_TYPE) {
						mediaItems = append(mediaItems, item)
					}
				}

				if textItem == nil && len(voiceTextItems) == 0 && len(mediaItems) == 0 {
					continue
				}

				conversationID := weixinStringValue(msg.FromUserID)
				textParts := make([]string, 0, 1+len(voiceTextItems))
				if textItem != nil && textItem.TextItem != nil && textItem.TextItem.Text != nil {
					trimmed := strings.TrimSpace(*textItem.TextItem.Text)
					if trimmed != "" {
						textParts = append(textParts, trimmed)
					}
				}
				for _, item := range voiceTextItems {
					if item.VoiceItem == nil || item.VoiceItem.Text == nil {
						continue
					}
					trimmed := strings.TrimSpace(*item.VoiceItem.Text)
					if trimmed != "" {
						textParts = append(textParts, trimmed)
					}
				}
				text := strings.Join(textParts, "\n\n")

				msgID := weixinStringValue(msg.MsgID)
				if msgID == "" {
					msgID = strconv.FormatInt(time.Now().UnixMilli(), 10)
				}

				attachments := make([]WeixinAttachment, 0)
				if len(mediaItems) > 0 {
					uploadsDir := filepath.Join(dataDir, "weixin-uploads")
					for idx, item := range mediaItems {
						attachment, err := downloadMediaItem(item, msgID, idx, uploadsDir)
						if err != nil {
							log(fmt.Sprintf("[weixin] attachment download failed (%s#%d): %s", conversationID, idx, formatError(err)))
							continue
						}
						attachments = append(attachments, attachment)
					}
					if len(attachments) > 0 {
						cleanUploads(uploadsDir)
					}
				}

				if text == "" && len(attachments) == 0 {
					continue
				}

				stopTyping, err := typingMgr.StartTyping(conversationID, msg.ContextToken)
				if err != nil {
					return err
				}

				requestText := text
				requestAttachments := attachments

				response, err := agent.Chat(WeixinChatRequest{
					ConversationID: conversationID,
					Text:           &requestText,
					Attachments:    requestAttachments,
				})
				if err != nil {
					if stopErr := stopTyping(); stopErr != nil {
						return stopErr
					}
					log(fmt.Sprintf("[weixin] agent error for %s: %s", conversationID, formatError(err)))
					continue
				}

				if stopErr := stopTyping(); stopErr != nil {
					return stopErr
				}

				fallbackNotices := make([]string, 0)
				for _, mediaAction := range response.MediaActions {
					err := func() error {
						if mediaAction.Caption != nil && *mediaAction.Caption != "" {
							if err := callSendMessage(baseURL, token, wechatUin, conversationID, *mediaAction.Caption, msg.ContextToken); err != nil {
								return err
							}
						}

						uploaded, err := uploadMediaAction(baseURL, token, wechatUin, conversationID, mediaAction, log)
						if err != nil {
							return err
						}

						return callSendMediaMessage(baseURL, token, wechatUin, conversationID, uploaded, msg.ContextToken)
					}()
					if err != nil {
						failedName := weixinMediaFileName(mediaAction)
						fallbackNotices = append(
							fallbackNotices,
							weixinMonitorI18nT("settings.channels.mediaSendFailed", map[string]string{"name": failedName}),
						)
						log(fmt.Sprintf("[weixin] media send error for %s: %s", conversationID, formatError(err)))
					}
				}

				finalTextParts := make([]string, 0, 1+len(fallbackNotices))
				if response.Text != nil && *response.Text != "" {
					finalTextParts = append(finalTextParts, *response.Text)
				}
				for _, notice := range fallbackNotices {
					if notice != "" {
						finalTextParts = append(finalTextParts, notice)
					}
				}

				finalText := strings.Join(finalTextParts, "\n\n")
				if finalText != "" {
					if err := callSendMessage(baseURL, token, wechatUin, conversationID, finalText, msg.ContextToken); err != nil {
						log(fmt.Sprintf("[weixin] send error for %s: %s", conversationID, formatError(err)))
					}
				}
			}

			return nil
		}()
		if err == nil {
			continue
		}

		if weixinSignalAborted(signal) {
			return nil
		}

		consecutiveFailures++
		log(fmt.Sprintf("[weixin] getUpdates error (%d/%d): %s", consecutiveFailures, MAX_CONSECUTIVE_FAILURES, err.Error()))

		if consecutiveFailures >= MAX_CONSECUTIVE_FAILURES {
			consecutiveFailures = 0
			if sleepErr := sleep(BACKOFF_DELAY_MS, signal); sleepErr != nil && !weixinSignalAborted(signal) {
				return sleepErr
			}
		} else {
			if sleepErr := sleep(RETRY_DELAY_MS, signal); sleepErr != nil && !weixinSignalAborted(signal) {
				return sleepErr
			}
		}
	}

	return nil
}

// StartMonitor starts the long-poll monitor in the background (non-blocking).
// Errors are logged via opts.Log. The loop stops when AbortSignal fires.
func StartMonitor(opts MonitorOptions) {
	logFn := opts.Log
	if logFn == nil {
		logFn = func(string) {}
	}

	go func() {
		randomBytes, err := weixinRandomBytes(4)
		if err != nil {
			if !weixinSignalAborted(opts.AbortSignal) {
				logFn(fmt.Sprintf("[weixin] monitor terminated unexpectedly: %s", err.Error()))
			}
			return
		}

		wechatUin := base64.StdEncoding.EncodeToString(randomBytes)
		if err := runMonitor(opts.BaseURL, opts.Token, opts.AccountID, opts.DataDir, opts.Agent, wechatUin, opts.AbortSignal, logFn); err != nil {
			if !weixinSignalAborted(opts.AbortSignal) {
				logFn(fmt.Sprintf("[weixin] monitor terminated unexpectedly: %s", err.Error()))
			}
		}
	}()
}

func weixinPKCS7Pad(buffer []byte, blockSize int) []byte {
	padding := blockSize - (len(buffer) % blockSize)
	if padding == 0 {
		padding = blockSize
	}

	return append(buffer, bytes.Repeat([]byte{byte(padding)}, padding)...)
}

func weixinPKCS7Unpad(buffer []byte, blockSize int) ([]byte, error) {
	if len(buffer) == 0 || len(buffer)%blockSize != 0 {
		return nil, errors.New("invalid PKCS7 data")
	}

	padding := int(buffer[len(buffer)-1])
	if padding == 0 || padding > blockSize || padding > len(buffer) {
		return nil, errors.New("invalid PKCS7 padding")
	}

	for _, value := range buffer[len(buffer)-padding:] {
		if int(value) != padding {
			return nil, errors.New("invalid PKCS7 padding")
		}
	}

	return buffer[:len(buffer)-padding], nil
}

func weixinMonitorToRecord(value any) (map[string]any, bool) {
	switch typed := value.(type) {
	case map[string]any:
		return typed, true
	case *map[string]any:
		if typed != nil {
			return *typed, true
		}
	}

	data, err := json.Marshal(value)
	if err != nil {
		return nil, false
	}

	var record map[string]any
	if err := json.Unmarshal(data, &record); err != nil {
		return nil, false
	}

	return record, true
}

func weixinRandomBytes(length int) ([]byte, error) {
	buffer := make([]byte, length)
	if _, err := rand.Read(buffer); err != nil {
		return nil, err
	}

	return buffer, nil
}

func weixinRandomUUID() (string, error) {
	buffer, err := weixinRandomBytes(16)
	if err != nil {
		return "", err
	}

	buffer[6] = (buffer[6] & 0x0f) | 0x40
	buffer[8] = (buffer[8] & 0x3f) | 0x80

	return fmt.Sprintf(
		"%08x-%04x-%04x-%04x-%012x",
		buffer[0:4],
		buffer[4:6],
		buffer[6:8],
		buffer[8:10],
		buffer[10:16],
	), nil
}

func weixinStringValue(value *string) string {
	if value == nil {
		return ""
	}

	return *value
}

func weixinStringPtr(value string) *string {
	return &value
}

func weixinDefaultString(value string, fallback string) string {
	if value == "" {
		return fallback
	}

	return value
}

func weixinSignalAborted(signal context.Context) bool {
	return signal != nil && signal.Err() != nil
}

func weixinInt64String(value *int64) string {
	if value == nil {
		return "<nil>"
	}

	return strconv.FormatInt(*value, 10)
}

func weixinMediaFileName(action channels.ChannelMediaAction) string {
	if action.FileName != nil && *action.FileName != "" {
		return *action.FileName
	}

	return filepath.Base(action.Path)
}

func weixinTruncateString(value string, limit int) string {
	if len(value) <= limit {
		return value
	}

	return value[:limit]
}
