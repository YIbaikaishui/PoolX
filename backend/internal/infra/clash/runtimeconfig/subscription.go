package runtimeconfig

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/Rain-kl/Foam/backend/internal/domain/clash"
	"gopkg.in/yaml.v3"
)

// SubscriptionRenderInput 描述一次「把端口配置的节点池导出为订阅 YAML」的输入。
type SubscriptionRenderInput struct {
	Profile clash.PortProfile
	Nodes   []*clash.ProxyNode
}

// SubscriptionResult 是可直接被 Clash/Mihomo 客户端导入的订阅内容。
// 与 RenderMihomoConfig 的端口预览片段不同：这里不包含 listeners /
// external-controller / secret 等内核运行时字段，只保留客户端需要的
// proxies + proxy-groups + rules。
type SubscriptionResult struct {
	Filename     string `json:"filename"`
	GroupName    string `json:"group_name"`
	StrategyType string `json:"strategy_type"`
	ProxyCount   int    `json:"proxy_count"`
	Checksum     string `json:"checksum"`
	Content      string `json:"content"`
}

// RenderSubscriptionConfig 把端口配置绑定的节点渲染成一份独立的订阅 YAML：
// 节点列表 + 按端口配置策略生成的代理组 + 让所有流量走该组的 MATCH 规则。
func RenderSubscriptionConfig(input SubscriptionRenderInput) (*SubscriptionResult, error) {
	if len(input.Nodes) == 0 {
		return nil, fmt.Errorf("请先选择至少一个节点")
	}

	proxies := make([]map[string]any, 0, len(input.Nodes))
	proxyNames := make([]string, 0, len(input.Nodes))
	usedProxyNames := make(map[string]int)
	for _, node := range input.Nodes {
		parsed, err := decodeNodeMetadata(node.MetadataJSON)
		if err != nil {
			return nil, fmt.Errorf("解析节点 %s 元数据失败: %v", node.Name, err)
		}
		proxyName := reserveUniqueName(node.Name, usedProxyNames)
		parsed["name"] = proxyName
		proxies = append(proxies, parsed)
		proxyNames = append(proxyNames, proxyName)
	}

	proxySettings := input.Profile.ProxySettings
	groupName := sanitizeRuntimeName(input.Profile.Name)
	if groupName == "" {
		groupName = "POOLX"
	}
	group := buildStrategyGroup(input.Profile, proxySettings, groupName, proxyNames)

	config := map[string]any{
		"proxies":      proxies,
		"proxy-groups": []map[string]any{group},
		"rules": []string{
			fmt.Sprintf("MATCH,%s", groupName),
		},
	}

	contentBytes, err := yaml.Marshal(config)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(contentBytes)

	renderedStrategy, _ := group["type"].(string)
	return &SubscriptionResult{
		Filename:     buildSubscriptionFilename(input.Profile.Name),
		GroupName:    groupName,
		StrategyType: renderedStrategy,
		ProxyCount:   len(proxies),
		Checksum:     hex.EncodeToString(sum[:]),
		Content:      string(contentBytes),
	}, nil
}

// buildSubscriptionFilename 生成安全的下载文件名：保留中文等普通字符，
// 只把路径分隔符、空白和文件系统非法字符替换成 "-"。
func buildSubscriptionFilename(profileName string) string {
	base := strings.TrimSpace(profileName)
	if base == "" {
		base = "poolx-pool"
	}
	replacer := strings.NewReplacer(
		"/", "-", "\\", "-", ":", "-", "*", "-", "?", "-",
		"\"", "-", "<", "-", ">", "-", "|", "-", " ", "-",
	)
	base = strings.Trim(replacer.Replace(base), "-.")
	if base == "" {
		base = "poolx-pool"
	}
	return base + ".yaml"
}
