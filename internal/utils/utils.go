package utils

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

const (
	APP_NAME = "multi-obs-launcher"
	VERSION  = "v1.0.1"
)

var versionModification = map[string]string{
	"v1.0.1": `1. change audio_only to audio_64kbps. 2. 自动更新tencent云直播推流地址. 3. 集成NDI-plugin`,
	"v1.0.0": `init release`,
}

func GetVersionModification() string {
	return versionModification[VERSION]
}

func UpdateServiceJsonSRTDomain(servicePath, newDomain string) error {
	raw, err := os.ReadFile(servicePath)
	if err != nil {
		return err
	}

	// 解析 JSON（不 marshal）
	var obj map[string]interface{}
	if err := json.Unmarshal(raw, &obj); err != nil {
		return err
	}
	settings := obj["settings"].(map[string]interface{})

	server := settings["server"].(string)
	keyStr := settings["key"].(string)

	// ======================================================
	// 1) 替换域名：包括 "srt://DOMAIN" 和 "::h=DOMAIN"
	// ======================================================
	// 主域名 srt://publish.numericgame.ph
	server = replaceHostInURL(server, newDomain)
	// Key 内若出现域名，同样替换
	keyStr = replaceHostInURL(keyStr, newDomain)

	// ======================================================
	// 2) 提取 streamKey
	// ======================================================
	// streamKey := extractStreamKeyFromServer(server)
	// if streamKey == "" {
	// 	return fmt.Errorf("cannot extract streamKey from: %s", server)
	// }

	// ======================================================
	// 3) 生成新 token
	// ======================================================
	// txTime, txSecret := GenTxSecret(streamKey)

	// ======================================================
	// 4) 替换 txSecret / txTime
	// ======================================================
	// server = replaceParam(server, "txSecret", txSecret)
	// server = replaceParam(server, "txTime", txTime)

	// keyStr = replaceParam(keyStr, "txSecret", txSecret)
	// keyStr = replaceParam(keyStr, "txTime", txTime)

	// ======================================================
	// 5) 不做 JSON 序列化，保持原格式 ➜ 手工构造
	// ======================================================
	out := fmt.Sprintf(
		`{"type":"%s","settings":{"server":"%s","use_auth":false,"bwtest":false,"key":"%s"}}`,
		obj["type"].(string),
		escapeJson(server),
		escapeJson(keyStr),
	)

	return os.WriteFile(servicePath, []byte(out), 0644)
}

func replaceHostInURL(s, newHost string) string {
	// 替换 srt://hostname:port
	if strings.HasPrefix(s, "srt://") {
		p := s[len("srt://"):]
		end := strings.Index(p, "?")
		hostPort := p
		if end > 0 {
			hostPort = p[:end]
		}
		if strings.Contains(hostPort, ":") {
			// keep port
			parts := strings.SplitN(hostPort, ":", 2)
			s = strings.Replace(s, parts[0], newHost, 1)
		}
	}

	// 替换 streamid 中的 ::h=hostname
	s = replaceParam(s, "h", newHost)

	return s
}

func extractStreamKeyFromServer(server string) string {
	//查找 r=live/xxx
	idx := strings.Index(server, "r=live/")
	if idx < 0 {
		return ""
	}

	s := server[idx+len("r=live/"):]
	end := strings.IndexAny(s, ",&")
	if end < 0 {
		return s
	}
	return s[:end]
}
