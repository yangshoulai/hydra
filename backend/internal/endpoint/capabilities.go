package endpoint

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
)

// JSONKeepaliveCapable 端点可选实现：响应是否一定是 JSON。
// 非流式保活会在正文前写入 JSON 空白字符，只有 JSON 响应才能安全使用。
type JSONKeepaliveCapable interface {
	SupportsJSONKeepalive() bool
}

// SupportsJSONKeepalive 端点未实现接口时默认支持（历史端点均返回 JSON）。
func SupportsJSONKeepalive(ep Endpoint) bool {
	if capable, ok := ep.(JSONKeepaliveCapable); ok {
		return capable.SupportsJSONKeepalive()
	}
	return true
}

// getModelFromJSONOrMultipart 从 JSON 或 multipart/form-data 请求中提取 model 字段。
func getModelFromJSONOrMultipart(req *http.Request, body []byte) (string, error) {
	contentType := req.Header.Get("Content-Type")
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		return "", fmt.Errorf("parse content type: %w", err)
	}
	if mediaType == "application/json" {
		return GetModelFromJSONBody(body)
	}
	if mediaType != "multipart/form-data" {
		return "", fmt.Errorf("unsupported content type: %s", mediaType)
	}
	boundary := params["boundary"]
	if boundary == "" {
		return "", errors.New("missing boundary in content type")
	}
	reader := multipart.NewReader(bytes.NewReader(body), boundary)
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", fmt.Errorf("read multipart: %w", err)
		}
		if part.FormName() == "model" {
			val, err := io.ReadAll(io.LimitReader(part, 1024))
			_ = part.Close()
			if err != nil {
				return "", err
			}
			if len(val) == 0 {
				return "", errors.New("model field is empty")
			}
			return string(val), nil
		}
		_ = part.Close()
	}
	return "", errors.New("model field is missing")
}

// configureJSONOrMultipartRequest 设置 Bearer 鉴权并改写 JSON 或 multipart 中的 model 字段。
func configureJSONOrMultipartRequest(req *http.Request, apiKey, modelName string, requestBody []byte) ([]byte, error) {
	req.Header.Set("Authorization", "Bearer "+apiKey)
	contentType := req.Header.Get("Content-Type")
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return nil, fmt.Errorf("parse content type: %w", err)
	}
	switch mediaType {
	case "application/json":
		return replaceRequestModel(requestBody, contentType, modelName)
	case "multipart/form-data":
		updatedBody, newContentType, err := replaceModelInMultipart(requestBody, contentType, modelName)
		if err != nil {
			return nil, fmt.Errorf("rewrite multipart model: %w", err)
		}
		req.Header.Set("Content-Type", newContentType)
		return updatedBody, nil
	default:
		return nil, fmt.Errorf("unsupported content type: %s", mediaType)
	}
}

// configureJSONRequest OpenAI 兼容 JSON 端点的通用配置
func configureJSONRequest(req *http.Request, apiKey, modelName string, requestBody []byte) ([]byte, error) {
	req.Header.Set("Authorization", "Bearer "+apiKey)
	if req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	return replaceRequestModel(requestBody, req.Header.Get("Content-Type"), modelName)
}

// setJSONTestBody 写入测试请求体
func setJSONTestBody(req *http.Request, apiKey string, data []byte) {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Body = io.NopCloser(bytes.NewReader(data))
	req.ContentLength = int64(len(data))
}
