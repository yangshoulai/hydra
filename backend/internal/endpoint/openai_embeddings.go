package endpoint

import (
	"encoding/json"
	"fmt"
	"net/http"
)

// EmbeddingsEndpoint OpenAI Embeddings 端点
type EmbeddingsEndpoint struct{}

func (e *EmbeddingsEndpoint) GetName() string        { return "OpenAI Embeddings" }
func (e *EmbeddingsEndpoint) GetType() string        { return TypeOpenAIEmbeddings }
func (e *EmbeddingsEndpoint) GetPath() string        { return "/v1/embeddings" }
func (e *EmbeddingsEndpoint) GetDescription() string { return "OpenAI Embeddings API（向量化）" }
func (e *EmbeddingsEndpoint) GetColor() string       { return "#0ea5e9" }

func (e *EmbeddingsEndpoint) ConfigureTestRequest(req *http.Request, apiKey string, modelName string) error {
	data, err := json.Marshal(map[string]any{"model": modelName, "input": "Hydra embedding connectivity test"})
	if err != nil {
		return err
	}
	setJSONTestBody(req, apiKey, data)
	return nil
}

func (e *EmbeddingsEndpoint) ValidateResponse(statusCode int, body []byte) (bool, string) {
	return validateJSONListResponse(statusCode, body, "data")
}

func (e *EmbeddingsEndpoint) ParseTokenUsage(_ []byte, responseBody string, isStream bool) (int64, int64) {
	return ParseUsage(TypeOpenAIEmbeddings, responseBody, isStream).LegacyCounts()
}

func (e *EmbeddingsEndpoint) ConfigureRequest(req *http.Request, apiKey string, modelName string, requestBody []byte) ([]byte, error) {
	return configureJSONRequest(req, apiKey, modelName, requestBody)
}

func (e *EmbeddingsEndpoint) GetModelFromRequest(_ *http.Request, body []byte) (string, error) {
	return GetModelFromJSONBody(body)
}

// validateJSONListResponse 校验 2xx JSON 响应中 field 为非空数组
func validateJSONListResponse(statusCode int, body []byte, field string) (bool, string) {
	if !IsSuccessStatusCode(statusCode) {
		return false, "non-success status code"
	}
	result, err := ValidateJSONResponse(body)
	if err != nil {
		return false, "invalid JSON response"
	}
	items, ok := result[field].([]any)
	if !ok || len(items) == 0 {
		if errMsg, ok := result["error"]; ok {
			errBytes, _ := json.Marshal(errMsg)
			return false, fmt.Sprintf("上游渠道异常: %s", string(errBytes))
		}
		return false, fmt.Sprintf("非法的响应报文: no %s", field)
	}
	return true, ""
}
