package utils

import (
	"crypto/md5"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"
)

// 注意：推流和拉流采用不同的key
const (
	TX_KEY_MAIN          = "2d3c5856d013241d1ffb949e98e7c6d1"
	TX_KEY_BACK          = "YNG7cTscaxDXXh3hJjc2"
	TX_PUBISH_TOKEN_DAYS = 30
)

func GenTxSecret(streamKey string) (string, string) {
	txTime := fmt.Sprintf("%X", time.Now().Add(TX_PUBISH_TOKEN_DAYS*24*time.Hour).Unix())
	hashInput := fmt.Sprintf("%s%s%s", TX_KEY_MAIN, streamKey, txTime)
	txSecret := fmt.Sprintf("%x", md5.Sum([]byte(hashInput)))
	return txTime, txSecret
}

// ---------------------
// 解析 r=live/gsp2w-fwv-ld4 得到 streamKey = gsp2w-fwv-ld4
// ---------------------
func ExtractStreamKey(rValue string) string {
	// r=live/xxxx
	if !strings.Contains(rValue, "/") {
		return rValue
	}
	parts := strings.Split(rValue, "/")
	return parts[len(parts)-1]
}

func UpdateServiceJsonTxSecret(servicePath string) error {
	// 读取原始 json（保持原文，不格式化）
	raw, err := os.ReadFile(servicePath)
	if err != nil {
		return err
	}

	// 解析 json（获得结构，但我们最终不 Marshal）
	var obj map[string]interface{}
	if err := json.Unmarshal(raw, &obj); err != nil {
		return err
	}

	settings := obj["settings"].(map[string]interface{})
	server := settings["server"].(string)
	keyStr := settings["key"].(string)

	// --------------------------
	// 2. 提取 streamKey
	// --------------------------
	streamKey := ""
	if idx := strings.Index(server, "r=live/"); idx > 0 {
		remain := server[idx+len("r=live/"):]
		end := strings.IndexAny(remain, ",&")
		if end == -1 {
			streamKey = remain
		} else {
			streamKey = remain[:end]
		}
	}
	if streamKey == "" {
		return fmt.Errorf("cannot extract streamKey from server")
	}

	// --------------------------
	// 3. 生成新的 txSecret / txTime
	// --------------------------
	txTime, txSecret := GenTxSecret(streamKey)

	// --------------------------
	// 4. 替换 txSecret / txTime
	// --------------------------
	server = replaceParam(server, "txSecret", txSecret)
	server = replaceParam(server, "txTime", txTime)

	keyStr = replaceParam(keyStr, "txSecret", txSecret)
	keyStr = replaceParam(keyStr, "txTime", txTime)

	// --------------------------
	// 5. 用原始方法字符串构建 JSON（不美化）
	// --------------------------
	// 保留 OBS 期望的字段顺序和结构
	out := fmt.Sprintf(
		`{"type":"%s","settings":{"server":"%s","use_auth":false,"bwtest":false,"key":"%s"}}`,
		obj["type"].(string),
		escapeJson(server),
		escapeJson(keyStr),
	)

	// 写回，不做格式化
	return os.WriteFile(servicePath, []byte(out), 0644)
}

// ---------------------------
// 替换 k=v 格式的参数值
// ---------------------------
func replaceParam(s, param, val string) string {
	tag := param + "="
	idx := strings.Index(s, tag)
	if idx == -1 {
		return s
	}
	start := idx + len(tag)
	end := start
	for end < len(s) && !strings.ContainsRune(",&", rune(s[end])) {
		end++
	}
	return s[:start] + val + s[end:]
}

// JSON 中需要转义的字符（非常少）
func escapeJson(s string) string {
	// 必须只转义双引号和反斜杠，不影响 &,?,=,,
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return s
}

