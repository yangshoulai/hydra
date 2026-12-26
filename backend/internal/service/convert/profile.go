package convert

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strconv"
	"strings"
)

// claudeProfile 描述 Claude 各代模型对请求参数的限制。
// 依据 Anthropic 官方文档：4.6 起使用自适应思考并弃用 budget_tokens；4.7 起拒绝采样参数；
// 5.5 代（Fable 为 5.1）起拒绝强制工具选择。
type claudeProfile struct {
	known            bool // 是否识别为 Claude；其它 Messages 兼容上游按保守写法处理
	adaptive         bool // thinking 只能使用 adaptive + effort
	alwaysThinking   bool // 默认即开启思考，无法通过省略参数关闭
	noSampling       bool // temperature / top_p 会被拒绝
	singleSampling   bool // temperature 与 top_p 不能同时指定
	noForcedTool     bool // tool_choice 的 any / tool 会被拒绝
	structuredOutput bool // 支持 output_config.format
	xhighEffort      bool // 支持 effort=xhigh
	defaultMaxTokens int64
}

var (
	claudeModernPattern = regexp.MustCompile(`claude-(opus|sonnet|haiku|fable|mythos)-(\d{1,2})(?:[-.](\d{1,2})(?:\D|$))?`)
	claudeLegacyPattern = regexp.MustCompile(`claude-(\d)(?:[-.](\d))?-(opus|sonnet|haiku)`)
	openAIReasoning     = regexp.MustCompile(`^(o\d|gpt-([5-9]|\d{2,})|codex)`)
	openAIClassic       = regexp.MustCompile(`^(gpt-3|gpt-4|chatgpt-)`)
)

func profileForClaude(model string) claudeProfile {
	name := strings.ToLower(model)
	family, version := "", 0
	if m := claudeModernPattern.FindStringSubmatch(name); m != nil {
		major, _ := strconv.Atoi(m[2])
		minor, _ := strconv.Atoi(m[3])
		family, version = m[1], major*100+minor
	} else if m := claudeLegacyPattern.FindStringSubmatch(name); m != nil {
		major, _ := strconv.Atoi(m[1])
		minor, _ := strconv.Atoi(m[2])
		family, version = m[3], major*100+minor
	} else {
		return claudeProfile{defaultMaxTokens: 8192}
	}
	p := claudeProfile{
		known:            true,
		adaptive:         version >= 406,
		alwaysThinking:   version >= 500,
		noSampling:       version >= 407,
		singleSampling:   version >= 401,
		structuredOutput: version >= 405,
		xhighEffort:      version >= 407,
		defaultMaxTokens: 8192,
	}
	switch family {
	case "fable", "mythos":
		p.noForcedTool = version >= 501
	case "opus", "sonnet":
		p.noForcedTool = version >= 505
	}
	switch {
	case p.adaptive:
		// 思考内容计入 max_tokens，默认值过小会在给出答案前被截断
		p.defaultMaxTokens = 32000
	case version <= 300:
		p.defaultMaxTokens = 4096
	}
	return p
}

// baseModelName 去掉渠道常见的「厂商/」前缀
func baseModelName(model string) string {
	name := strings.ToLower(strings.TrimSpace(model))
	if i := strings.LastIndexByte(name, '/'); i >= 0 {
		name = name[i+1:]
	}
	return name
}

// isOpenAIReasoningModel o 系列与 GPT-5 及以后：使用 max_completion_tokens，拒绝采样参数与 stop
func isOpenAIReasoningModel(model string) bool {
	return openAIReasoning.MatchString(baseModelName(model))
}

// isOpenAIClassicModel GPT-3.5 / GPT-4 系列：不接受 reasoning_effort
func isOpenAIClassicModel(model string) bool {
	return openAIClassic.MatchString(baseModelName(model))
}

// openAIToolNameLimit OpenAI 工具名最长 64 个字符，Anthropic 允许 128（MCP 工具名经常超过 64）
const openAIToolNameLimit = 64

// shortToolName 把超长工具名确定性地缩短，便于在响应中还原
func shortToolName(name string) string {
	if len(name) <= openAIToolNameLimit {
		return name
	}
	sum := sha256.Sum256([]byte(name))
	suffix := "_" + hex.EncodeToString(sum[:4])
	return name[:openAIToolNameLimit-len(suffix)] + suffix
}

// toolNameRestorer 根据客户端请求中的工具列表，还原被缩短的工具名
func toolNameRestorer(clientRequest []byte) map[string]string {
	names := map[string]string{}
	if len(clientRequest) == 0 {
		return names
	}
	req, err := decode(clientRequest)
	if err != nil {
		return names
	}
	for _, raw := range asSlice(req["tools"]) {
		name := asString(asMap(raw)["name"])
		if short := shortToolName(name); short != name {
			names[short] = name
		}
	}
	return names
}

func restoreToolName(names map[string]string, name string) string {
	if original, ok := names[name]; ok {
		return original
	}
	return name
}

// shortUserID OpenAI 的 user 字段最长 64 个字符，超长时使用摘要
func shortUserID(user string) string {
	if len(user) <= 64 {
		return user
	}
	sum := sha256.Sum256([]byte(user))
	return hex.EncodeToString(sum[:])
}

var invalidToolID = regexp.MustCompile(`[^a-zA-Z0-9_-]`)

// anthropicToolID Anthropic 只接受字母、数字、下划线与连字符
func anthropicToolID(id string) string {
	return invalidToolID.ReplaceAllString(id, "_")
}
