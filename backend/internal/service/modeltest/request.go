package modeltest

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"

	"github.com/yangshoulai/hydra/internal/endpoint"
	"github.com/yangshoulai/hydra/internal/models"
)

// 请求构造：在端点默认测试请求的基础上写入提示词、图像参数、流式开关与客户端请求头。

const (
	defaultImageTestSize    = "1024x1024"
	defaultImageTestQuality = "low"
)

var imageTestAllowedSizes = map[string]struct{}{
	"256x256":   {},
	"512x512":   {},
	"1024x1024": {},
	"1024x1536": {},
	"1536x1024": {},
	"1024x1792": {},
	"1792x1024": {},
	"auto":      {},
}

var imageTestAllowedQualities = map[string]struct{}{
	"low":      {},
	"medium":   {},
	"high":     {},
	"auto":     {},
	"standard": {},
	"hd":       {},
}

func resolveImageTestSize(size string) (string, error) {
	value := strings.TrimSpace(size)
	if value == "" {
		return defaultImageTestSize, nil
	}
	if _, ok := imageTestAllowedSizes[value]; !ok {
		return "", fmt.Errorf("unsupported image_size %q", value)
	}
	return value, nil
}

func resolveImageTestQuality(quality string) (string, error) {
	value := strings.TrimSpace(quality)
	if value == "" {
		return defaultImageTestQuality, nil
	}
	if _, ok := imageTestAllowedQualities[value]; !ok {
		return "", fmt.Errorf("unsupported image_quality %q", value)
	}
	return value, nil
}

func applyPromptToTestRequest(req *http.Request, endpointType string, prompt string) error {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return nil
	}

	switch endpointType {
	case endpoint.TypeOpenAIChatCompletions, endpoint.TypeAnthropicMessages:
		payload, err := readJSONRequestPayload(req)
		if err != nil {
			return err
		}
		payload["messages"] = []map[string]any{
			{
				"role":    "user",
				"content": prompt,
			},
		}
		return writeJSONRequestPayload(req, payload)
	case endpoint.TypeOpenAIResponses:
		payload, err := readJSONRequestPayload(req)
		if err != nil {
			return err
		}
		payload["input"] = []map[string]any{
			{
				"role": "user",
				"content": []map[string]string{
					{"type": "input_text", "text": prompt},
				},
			},
		}
		return writeJSONRequestPayload(req, payload)
	case endpoint.TypeOpenAIImagesGenerations:
		payload, err := readJSONRequestPayload(req)
		if err != nil {
			return err
		}
		payload["prompt"] = prompt
		return writeJSONRequestPayload(req, payload)
	default:
		return nil
	}
}

func applyImageGenerationTestOptions(req *http.Request, size, quality string) error {
	payload, err := readJSONRequestPayload(req)
	if err != nil {
		return err
	}
	if strings.TrimSpace(size) == "" {
		size = defaultImageTestSize
	}
	if strings.TrimSpace(quality) == "" {
		quality = defaultImageTestQuality
	}
	payload["size"] = size
	payload["quality"] = quality
	return writeJSONRequestPayload(req, payload)
}

func readJSONRequestPayload(req *http.Request) (map[string]any, error) {
	if req.Body == nil {
		return nil, fmt.Errorf("request body is empty")
	}
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	_ = req.Body.Close()

	payload := map[string]any{}
	if len(body) > 0 {
		if err := json.Unmarshal(body, &payload); err != nil {
			return nil, err
		}
	}

	req.Body = io.NopCloser(bytes.NewReader(body))
	req.ContentLength = int64(len(body))
	return payload, nil
}

func writeJSONRequestPayload(req *http.Request, payload map[string]any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req.Body = io.NopCloser(bytes.NewReader(data))
	req.ContentLength = int64(len(data))
	req.Header.Set("Content-Type", "application/json")
	return nil
}

func applyImageEditTestPayload(req *http.Request, apiKey, modelName, prompt, imageData, size, quality string) error {
	imageBytes, fileName, imageMIME, err := decodeImageData(imageData)
	if err != nil {
		return err
	}

	if strings.TrimSpace(prompt) == "" {
		prompt = "请将图片中的背景替换为星空"
	}
	if strings.TrimSpace(size) == "" {
		size = defaultImageTestSize
	}
	if strings.TrimSpace(quality) == "" {
		quality = defaultImageTestQuality
	}

	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)

	if err := writer.WriteField("model", modelName); err != nil {
		return err
	}
	if err := writer.WriteField("prompt", prompt); err != nil {
		return err
	}
	if err := writer.WriteField("size", size); err != nil {
		return err
	}
	if err := writer.WriteField("quality", quality); err != nil {
		return err
	}

	part, err := createImageFormFile(writer, "image", fileName, imageMIME)
	if err != nil {
		return err
	}
	if _, err := part.Write(imageBytes); err != nil {
		return err
	}

	if err := writer.Close(); err != nil {
		return err
	}

	data := buf.Bytes()
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Body = io.NopCloser(bytes.NewBuffer(data))
	req.ContentLength = int64(len(data))
	return nil
}

func createImageFormFile(writer *multipart.Writer, fieldName, fileName, contentType string) (io.Writer, error) {
	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{
		"name":     fieldName,
		"filename": fileName,
	}))
	header.Set("Content-Type", contentType)
	return writer.CreatePart(header)
}

func decodeImageData(imageData string) ([]byte, string, string, error) {
	raw := strings.TrimSpace(imageData)
	if raw == "" {
		return nil, "", "", fmt.Errorf("image_data is empty")
	}

	declaredMIME := ""
	if strings.HasPrefix(strings.ToLower(raw), "data:") {
		parts := strings.SplitN(raw, ",", 2)
		if len(parts) != 2 {
			return nil, "", "", fmt.Errorf("invalid data URL")
		}
		meta := parts[0]
		if !strings.Contains(strings.ToLower(meta), ";base64") {
			return nil, "", "", fmt.Errorf("only base64 data URL is supported")
		}
		raw = parts[1]
		declaredMIME = extractDataURLMIME(meta)
	}

	data, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		data, err = base64.RawStdEncoding.DecodeString(raw)
		if err != nil {
			return nil, "", "", fmt.Errorf("invalid base64 image_data")
		}
	}
	if len(data) == 0 {
		return nil, "", "", fmt.Errorf("decoded image is empty")
	}

	imageMIME := detectImageMIME(data)
	if imageMIME == "" {
		imageMIME = normalizeImageMIME(declaredMIME)
	}
	if imageMIME == "" {
		imageMIME = "image/png"
	}

	return data, "test-image." + imageFileExt(imageMIME), imageMIME, nil
}

func extractDataURLMIME(meta string) string {
	meta = strings.TrimSpace(meta)
	if !strings.HasPrefix(strings.ToLower(meta), "data:") {
		return ""
	}
	mediaType := strings.TrimSpace(meta[len("data:"):])
	if idx := strings.Index(mediaType, ";"); idx >= 0 {
		mediaType = mediaType[:idx]
	}
	return normalizeImageMIME(mediaType)
}

func normalizeImageMIME(value string) string {
	mediaType := strings.ToLower(strings.TrimSpace(value))
	if idx := strings.Index(mediaType, ";"); idx >= 0 {
		mediaType = strings.TrimSpace(mediaType[:idx])
	}
	switch mediaType {
	case "image/jpg":
		return "image/jpeg"
	case "image/png", "image/jpeg", "image/webp", "image/gif":
		return mediaType
	default:
		if strings.HasPrefix(mediaType, "image/") {
			return mediaType
		}
		return ""
	}
}

func detectImageMIME(data []byte) string {
	switch {
	case len(data) >= 8 &&
		data[0] == 0x89 && data[1] == 'P' && data[2] == 'N' && data[3] == 'G' &&
		data[4] == '\r' && data[5] == '\n' && data[6] == 0x1a && data[7] == '\n':
		return "image/png"
	case len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff:
		return "image/jpeg"
	case len(data) >= 6 && (string(data[:6]) == "GIF87a" || string(data[:6]) == "GIF89a"):
		return "image/gif"
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return "image/webp"
	default:
		return ""
	}
}

func imageFileExt(imageMIME string) string {
	switch normalizeImageMIME(imageMIME) {
	case "image/jpeg":
		return "jpg"
	case "image/webp":
		return "webp"
	case "image/gif":
		return "gif"
	case "image/png":
		return "png"
	default:
		subtype := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(imageMIME)), "image/")
		if subtype == "" || subtype == imageMIME {
			return "png"
		}
		if idx := strings.Index(subtype, "+"); idx >= 0 {
			subtype = subtype[:idx]
		}
		return strings.NewReplacer("/", "-", "\\", "-", " ", "-").Replace(subtype)
	}
}

func supportsStreamTest(endpointType string) bool {
	switch endpointType {
	case endpoint.TypeOpenAIChatCompletions,
		endpoint.TypeOpenAIResponses,
		endpoint.TypeAnthropicMessages:
		return true
	default:
		return false
	}
}

func applyStreamMode(req *http.Request, endpointType string) error {
	switch endpointType {
	case endpoint.TypeOpenAIChatCompletions,
		endpoint.TypeOpenAIResponses,
		endpoint.TypeAnthropicMessages:
		return setJSONRequestStream(req, true)
	default:
		return fmt.Errorf("endpoint %s 不支持流式测试", endpointType)
	}
}

func setJSONRequestStream(req *http.Request, stream bool) error {
	if req.Body == nil {
		return fmt.Errorf("request body is empty")
	}
	originalBody := req.Body
	body, err := io.ReadAll(originalBody)
	_ = originalBody.Close()
	if err != nil {
		return err
	}

	payload := map[string]any{}
	if len(body) > 0 {
		if err := json.Unmarshal(body, &payload); err != nil {
			return err
		}
	}
	payload["stream"] = stream

	updatedBody, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	req.Body = io.NopCloser(bytes.NewReader(updatedBody))
	req.ContentLength = int64(len(updatedBody))
	req.Header.Set("Content-Type", "application/json")
	return nil
}

func applyModelTestClientHeaders(req *http.Request, headers map[string]string) {
	if req == nil || len(headers) == 0 {
		return
	}
	for key, value := range headers {
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if key == "" || value == "" || isProtectedModelTestClientHeader(key) {
			continue
		}
		req.Header.Set(key, value)
	}
}

func isProtectedModelTestClientHeader(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "authorization",
		"x-api-key",
		"x-goog-api-key",
		"cookie",
		"set-cookie",
		"content-type",
		"content-length",
		"host":
		return true
	default:
		return false
	}
}

func filterKeysByGroups(keys []*models.ChannelKey, keyGroups []string) []*models.ChannelKey {
	groupSet := make(map[string]struct{})
	for _, group := range keyGroups {
		group = strings.TrimSpace(group)
		if group == "" {
			continue
		}
		groupSet[group] = struct{}{}
	}

	if len(groupSet) == 0 {
		groupSet["Default"] = struct{}{}
	}

	filtered := make([]*models.ChannelKey, 0, len(keys))
	for _, key := range keys {
		group := strings.TrimSpace(key.ChannelKeyGroup)
		if group == "" {
			group = "Default"
		}
		if _, ok := groupSet[group]; ok {
			filtered = append(filtered, key)
		}
	}
	return filtered
}
