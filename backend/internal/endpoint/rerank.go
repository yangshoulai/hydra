package endpoint

import (
	"encoding/json"
	"net/http"
)

// RerankEndpoint 文档重排序端点（Jina / SiliconFlow / Xinference / vLLM 等通用格式）
//
// 请求：{"model","query","documents":[...],"top_n"}；响应：{"results":[{"index","relevance_score"}],"usage"|"meta"}
type RerankEndpoint struct{}

func (e *RerankEndpoint) GetName() string { return "Rerank" }
func (e *RerankEndpoint) GetType() string { return TypeRerank }
func (e *RerankEndpoint) GetPath() string { return "/v1/rerank" }
func (e *RerankEndpoint) GetDescription() string {
	return "Rerank API（文档重排序，Jina/Cohere v1 兼容格式）"
}
func (e *RerankEndpoint) GetColor() string { return "#a855f7" }

func (e *RerankEndpoint) ConfigureTestRequest(req *http.Request, apiKey string, modelName string) error {
	data, err := json.Marshal(map[string]any{
		"model":     modelName,
		"query":     "What is the capital of France?",
		"documents": []string{"Paris is the capital of France.", "Bananas are yellow."},
		"top_n":     2,
	})
	if err != nil {
		return err
	}
	setJSONTestBody(req, apiKey, data)
	return nil
}

func (e *RerankEndpoint) ValidateResponse(statusCode int, body []byte) (bool, string) {
	return validateJSONListResponse(statusCode, body, "results")
}

func (e *RerankEndpoint) ParseTokenUsage(_ []byte, responseBody string, isStream bool) (int64, int64) {
	return ParseUsage(TypeRerank, responseBody, isStream).LegacyCounts()
}

func (e *RerankEndpoint) ConfigureRequest(req *http.Request, apiKey string, modelName string, requestBody []byte) ([]byte, error) {
	return configureJSONRequest(req, apiKey, modelName, requestBody)
}

func (e *RerankEndpoint) GetModelFromRequest(_ *http.Request, body []byte) (string, error) {
	return GetModelFromJSONBody(body)
}
