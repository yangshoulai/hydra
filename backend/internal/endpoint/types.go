package endpoint

// 端点类型常量（用于数据库存储与路由匹配）
const (
	TypeOpenAIChatCompletions   = "OpenAIChatCompletions"
	TypeOpenAIResponses         = "OpenAIResponses"
	TypeOpenAIImagesGenerations = "OpenAIImagesGenerations"
	TypeOpenAIImagesEdits       = "OpenAIImagesEdits"
	TypeAnthropicMessages       = "AnthropicMessages"

	TypeOpenAIEmbeddings          = "OpenAIEmbeddings"
	TypeOpenAIAudioSpeech         = "OpenAIAudioSpeech"
	TypeOpenAIAudioTranscriptions = "OpenAIAudioTranscriptions"
	TypeOpenAIAudioTranslations   = "OpenAIAudioTranslations"
	TypeRerank                    = "Rerank"
)
