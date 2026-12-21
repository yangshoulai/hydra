package endpoint

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
)

// AudioSpeechEndpoint OpenAI 文本转语音端点（响应为二进制音频）
type AudioSpeechEndpoint struct{}

func (e *AudioSpeechEndpoint) GetName() string { return "OpenAI Audio Speech" }
func (e *AudioSpeechEndpoint) GetType() string { return TypeOpenAIAudioSpeech }
func (e *AudioSpeechEndpoint) GetPath() string { return "/v1/audio/speech" }
func (e *AudioSpeechEndpoint) GetDescription() string {
	return "OpenAI Audio Speech API（文本转语音）"
}
func (e *AudioSpeechEndpoint) GetColor() string { return "#f59e0b" }

// SupportsJSONKeepalive 音频是二进制响应，不能在正文前写入 JSON 空白保活
func (e *AudioSpeechEndpoint) SupportsJSONKeepalive() bool { return false }

func (e *AudioSpeechEndpoint) ConfigureTestRequest(req *http.Request, apiKey string, modelName string) error {
	data, err := json.Marshal(map[string]any{"model": modelName, "input": "Hydra connectivity test.", "voice": "alloy", "response_format": "mp3"})
	if err != nil {
		return err
	}
	setJSONTestBody(req, apiKey, data)
	return nil
}

func (e *AudioSpeechEndpoint) ValidateResponse(statusCode int, body []byte) (bool, string) {
	if !IsSuccessStatusCode(statusCode) {
		return false, "non-success status code"
	}
	if len(body) == 0 {
		return false, "空音频响应"
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) > 0 && trimmed[0] == '{' {
		if result, err := ValidateJSONResponse(trimmed); err == nil {
			if errMsg, ok := result["error"]; ok {
				errBytes, _ := json.Marshal(errMsg)
				return false, "上游渠道异常: " + string(errBytes)
			}
		}
	}
	return true, ""
}

func (e *AudioSpeechEndpoint) ParseTokenUsage(_ []byte, _ string, _ bool) (int64, int64) {
	return 0, 0
}

func (e *AudioSpeechEndpoint) ConfigureRequest(req *http.Request, apiKey string, modelName string, requestBody []byte) ([]byte, error) {
	return configureJSONRequest(req, apiKey, modelName, requestBody)
}

func (e *AudioSpeechEndpoint) GetModelFromRequest(_ *http.Request, body []byte) (string, error) {
	return GetModelFromJSONBody(body)
}

// AudioTranscriptionEndpoint 语音转文字 / 语音翻译端点（multipart 上传音频文件）
type AudioTranscriptionEndpoint struct {
	typ, name, path, description, color string
}

// NewAudioTranscriptionsEndpoint OpenAI 语音转写
func NewAudioTranscriptionsEndpoint() *AudioTranscriptionEndpoint {
	return &AudioTranscriptionEndpoint{
		typ: TypeOpenAIAudioTranscriptions, name: "OpenAI Audio Transcriptions", path: "/v1/audio/transcriptions",
		description: "OpenAI Audio Transcriptions API（语音转文字）", color: "#14b8a6",
	}
}

// NewAudioTranslationsEndpoint OpenAI 语音翻译（翻译为英文）
func NewAudioTranslationsEndpoint() *AudioTranscriptionEndpoint {
	return &AudioTranscriptionEndpoint{
		typ: TypeOpenAIAudioTranslations, name: "OpenAI Audio Translations", path: "/v1/audio/translations",
		description: "OpenAI Audio Translations API（语音翻译为英文）", color: "#06b6d4",
	}
}

func (e *AudioTranscriptionEndpoint) GetName() string        { return e.name }
func (e *AudioTranscriptionEndpoint) GetType() string        { return e.typ }
func (e *AudioTranscriptionEndpoint) GetPath() string        { return e.path }
func (e *AudioTranscriptionEndpoint) GetDescription() string { return e.description }
func (e *AudioTranscriptionEndpoint) GetColor() string       { return e.color }

// SupportsJSONKeepalive response_format=text/srt/vtt 时响应不是 JSON
func (e *AudioTranscriptionEndpoint) SupportsJSONKeepalive() bool { return false }

func (e *AudioTranscriptionEndpoint) ConfigureTestRequest(req *http.Request, apiKey string, modelName string) error {
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	if err := writer.WriteField("model", modelName); err != nil {
		return err
	}
	part, err := writer.CreateFormFile("file", "hydra-test.wav")
	if err != nil {
		return err
	}
	if _, err := part.Write(silentWAV(1)); err != nil {
		return err
	}
	if err := writer.Close(); err != nil {
		return err
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+apiKey)
	data := buf.Bytes()
	req.Body = io.NopCloser(bytes.NewReader(data))
	req.ContentLength = int64(len(data))
	return nil
}

func (e *AudioTranscriptionEndpoint) ValidateResponse(statusCode int, body []byte) (bool, string) {
	if !IsSuccessStatusCode(statusCode) {
		return false, "non-success status code"
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		// text / srt / vtt 格式；静音测试音频可能转写为空，只要成功返回即视为可用
		return true, ""
	}
	result, err := ValidateJSONResponse(trimmed)
	if err != nil {
		return false, "invalid JSON response"
	}
	if errMsg, ok := result["error"]; ok {
		errBytes, _ := json.Marshal(errMsg)
		return false, "上游渠道异常: " + string(errBytes)
	}
	if _, ok := result["text"]; !ok {
		return false, "非法的响应报文: no text"
	}
	return true, ""
}

func (e *AudioTranscriptionEndpoint) ParseTokenUsage(_ []byte, responseBody string, isStream bool) (int64, int64) {
	if !strings.HasPrefix(strings.TrimSpace(responseBody), "{") && !isStream {
		return 0, 0
	}
	return ParseUsage(e.typ, responseBody, isStream).LegacyCounts()
}

func (e *AudioTranscriptionEndpoint) ConfigureRequest(req *http.Request, apiKey string, modelName string, requestBody []byte) ([]byte, error) {
	return configureJSONOrMultipartRequest(req, apiKey, modelName, requestBody)
}

func (e *AudioTranscriptionEndpoint) GetModelFromRequest(req *http.Request, body []byte) (string, error) {
	return getModelFromJSONOrMultipart(req, body)
}

// silentWAV 生成指定秒数的 16kHz 单声道 16-bit PCM 静音 WAV，用于连通性测试。
func silentWAV(seconds int) []byte {
	const sampleRate, bitsPerSample, channels = 16000, 16, 1
	dataSize := seconds * sampleRate * channels * bitsPerSample / 8
	var buf bytes.Buffer
	buf.WriteString("RIFF")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(36+dataSize))
	buf.WriteString("WAVEfmt ")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(channels))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(sampleRate))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(sampleRate*channels*bitsPerSample/8))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(channels*bitsPerSample/8))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(bitsPerSample))
	buf.WriteString("data")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(dataSize))
	buf.Write(make([]byte, dataSize))
	return buf.Bytes()
}
