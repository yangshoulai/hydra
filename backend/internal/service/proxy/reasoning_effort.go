package proxy

import (
	"encoding/json"
	"strings"
)

// extractReasoningEffort 只记录客户端显式传入的程度，不推测模型默认值。
func extractReasoningEffort(body []byte) string {
	var payload struct {
		ReasoningEffort string `json:"reasoning_effort"`
		Reasoning       struct {
			Effort string `json:"effort"`
		} `json:"reasoning"`
		OutputConfig struct {
			Effort string `json:"effort"`
		} `json:"output_config"`
	}
	if json.Unmarshal(body, &payload) != nil {
		return ""
	}
	for _, value := range []string{payload.Reasoning.Effort, payload.ReasoningEffort, payload.OutputConfig.Effort} {
		value = strings.TrimSpace(value)
		if value != "" && len(value) <= 50 {
			return value
		}
	}
	return ""
}
