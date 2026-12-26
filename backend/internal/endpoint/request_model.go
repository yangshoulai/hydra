package endpoint

import (
	"bytes"
	"encoding/json"
	"strings"
)

// replaceRequestModel 只改写顶层 model 字段；其余内容按原始字节保留，避免大整数丢失精度。
func replaceRequestModel(requestBody []byte, contentType string, modelName string) ([]byte, error) {
	if len(requestBody) == 0 {
		return requestBody, nil
	}
	if !strings.Contains(strings.ToLower(contentType), "application/json") {
		return requestBody, nil
	}

	var payload map[string]json.RawMessage
	if err := json.Unmarshal(requestBody, &payload); err != nil {
		return nil, err
	}
	encodedModel, err := json.Marshal(modelName)
	if err != nil {
		return nil, err
	}
	if payload == nil {
		payload = map[string]json.RawMessage{}
	}
	payload["model"] = encodedModel
	return EncodeJSON(payload)
}

// EncodeJSON 编码为 JSON，不转义 HTML 字符
func EncodeJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}
