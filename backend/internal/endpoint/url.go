package endpoint

import (
	"regexp"
	"strings"
)

// versionedBase 匹配已包含版本段的渠道地址，如 …/v1、…/api/v3、…/v1beta/openai
var versionedBase = regexp.MustCompile(`/v\d+[a-z0-9]*(/openai)?$`)

// JoinURL 拼接渠道地址与接口路径。
// 渠道地址已包含版本段时不再重复追加 /v1，因此 https://host 与 https://host/v1 等价，
// 也支持版本号不是 v1 的上游（如 /api/v3、/api/paas/v4）。
func JoinURL(baseURL, path string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	path = "/" + strings.TrimLeft(path, "/")
	if versionedBase.MatchString(base) {
		path = strings.TrimPrefix(path, "/v1")
	}
	return base + path
}
