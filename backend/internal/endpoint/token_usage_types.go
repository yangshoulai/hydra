package endpoint

// TokenUsage 使用可空计数区分未上报和真实零；缓存与推理字段是总量的子项。
type TokenUsage struct {
	SchemaVersion           int    `json:"schema_version"`
	ParserVersion           int    `json:"parser_version"`
	Protocol                string `json:"protocol"`
	Source                  string `json:"source"`
	Normalization           string `json:"normalization"`
	Status                  string `json:"status"`
	InputTokens             *int64 `json:"input_tokens"`
	InputUncachedTokens     *int64 `json:"input_uncached_tokens"`
	CacheReadInputTokens    *int64 `json:"cache_read_input_tokens"`
	CacheWriteInputTokens   *int64 `json:"cache_write_input_tokens"`
	CacheWrite5mInputTokens *int64 `json:"cache_write_5m_input_tokens"`
	CacheWrite1hInputTokens *int64 `json:"cache_write_1h_input_tokens"`
	OutputTokens            *int64 `json:"output_tokens"`
	ReasoningOutputTokens   *int64 `json:"reasoning_output_tokens"`
	TotalTokens             *int64 `json:"total_tokens"`
	InputTextTokens         *int64 `json:"input_text_tokens"`
	InputAudioTokens        *int64 `json:"input_audio_tokens"`
	InputImageTokens        *int64 `json:"input_image_tokens"`
	OutputTextTokens        *int64 `json:"output_text_tokens"`
	OutputAudioTokens       *int64 `json:"output_audio_tokens"`
	OutputImageTokens       *int64 `json:"output_image_tokens"`
	RawUsageJSON            string `gorm:"type:text" json:"raw_usage_json"`
	Error                   string `json:"error"`
}

func (u TokenUsage) LegacyCounts() (int64, int64) {
	var input, output int64
	if u.Status == "invalid" {
		return 0, 0
	}
	if u.InputTokens != nil {
		input = *u.InputTokens
	}
	if u.OutputTokens != nil {
		output = *u.OutputTokens
	}
	return input, output
}
