package runtimeconfig_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Rain-kl/Foam/backend/internal/domain/clash"
	"github.com/Rain-kl/Foam/backend/internal/infra/clash/proxy"
	"github.com/Rain-kl/Foam/backend/internal/infra/clash/runtimeconfig"
	"gopkg.in/yaml.v3"
)

func newSubscriptionNode(t *testing.T, id int, name, nodeType, server string, port int) *clash.ProxyNode {
	t.Helper()
	meta, err := json.Marshal(map[string]any{
		"name":     name,
		"type":     nodeType,
		"server":   server,
		"port":     port,
		"cipher":   "aes-128-gcm",
		"password": "pass",
	})
	if err != nil {
		t.Fatalf("marshal metadata: %v", err)
	}
	return &clash.ProxyNode{
		ID:           id,
		Name:         name,
		Type:         nodeType,
		Server:       server,
		Port:         port,
		MetadataJSON: string(meta),
		Enabled:      true,
	}
}

func decodeSubscriptionYAML(t *testing.T, content string) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(content), &doc); err != nil {
		t.Fatalf("exported YAML is not decodable: %v\n%s", err, content)
	}
	return doc
}

func TestRenderSubscriptionConfig_RotationMapsToLoadBalanceRoundRobin(t *testing.T) {
	input := runtimeconfig.SubscriptionRenderInput{
		Profile: clash.PortProfile{
			ID:   7,
			Name: "Pool-Alpha",
			ProxySettings: clash.PortProfileProxySettings{
				StrategyType: clash.PortProfileStrategyRotation,
			},
		},
		Nodes: []*clash.ProxyNode{
			newSubscriptionNode(t, 1, "HK-01", "ss", "1.1.1.1", 8388),
			newSubscriptionNode(t, 2, "JP-01", "ss", "2.2.2.2", 8388),
		},
	}

	res, err := runtimeconfig.RenderSubscriptionConfig(input)
	if err != nil {
		t.Fatalf("RenderSubscriptionConfig failed: %v", err)
	}
	if res.ProxyCount != 2 {
		t.Errorf("expected proxy_count 2, got %d", res.ProxyCount)
	}
	if res.GroupName != "Pool-Alpha" {
		t.Errorf("expected group name Pool-Alpha, got %q", res.GroupName)
	}
	if res.StrategyType != clash.PortProfileStrategyLoadBalance {
		t.Errorf("rotation should render as load-balance, got %q", res.StrategyType)
	}
	if res.Filename != "Pool-Alpha.yaml" {
		t.Errorf("expected filename Pool-Alpha.yaml, got %q", res.Filename)
	}
	if len(res.Checksum) != 64 {
		t.Errorf("expected sha256 hex checksum, got %q", res.Checksum)
	}

	doc := decodeSubscriptionYAML(t, res.Content)

	// 订阅只包含客户端需要的三块，不能泄漏内核运行时字段。
	for _, forbidden := range []string{"listeners", "external-controller", "secret", "fragment_kind"} {
		if _, exists := doc[forbidden]; exists {
			t.Errorf("subscription export must not contain runtime field %q", forbidden)
		}
	}

	proxies, ok := doc["proxies"].([]any)
	if !ok || len(proxies) != 2 {
		t.Fatalf("expected 2 proxies in exported YAML, got %#v", doc["proxies"])
	}

	groups, ok := doc["proxy-groups"].([]any)
	if !ok || len(groups) != 1 {
		t.Fatalf("expected exactly 1 proxy-group, got %#v", doc["proxy-groups"])
	}
	group, ok := groups[0].(map[string]any)
	if !ok {
		t.Fatalf("proxy-group is not a mapping: %#v", groups[0])
	}
	if group["name"] != "Pool-Alpha" {
		t.Errorf("expected group name Pool-Alpha, got %v", group["name"])
	}
	if group["type"] != clash.PortProfileStrategyLoadBalance {
		t.Errorf("expected rendered group type load-balance, got %v", group["type"])
	}
	if group["strategy"] != "round-robin" {
		t.Errorf("expected rotation group strategy round-robin, got %v", group["strategy"])
	}
	if group["url"] == "" || group["url"] == nil {
		t.Errorf("expected url-test url on rotation group, got %v", group["url"])
	}
	if group["interval"] == nil {
		t.Errorf("expected interval on rotation group")
	}
	members, _ := group["proxies"].([]any)
	if len(members) != 2 || members[0] != "HK-01" || members[1] != "JP-01" {
		t.Errorf("unexpected group members: %#v", members)
	}

	rules, ok := doc["rules"].([]any)
	if !ok || len(rules) != 1 || rules[0] != "MATCH,Pool-Alpha" {
		t.Errorf("expected rules [MATCH,Pool-Alpha], got %#v", doc["rules"])
	}

	// 导出的 YAML 必须能被 PoolX 自己的解析器无损重新读入。
	parsed, err := proxy.ParseYAML([]byte(res.Content))
	if err != nil {
		t.Fatalf("exported YAML cannot be re-parsed by proxy.ParseYAML: %v", err)
	}
	if len(parsed.Nodes) != 2 {
		t.Fatalf("expected 2 parsed nodes, got %d (issues=%v)", len(parsed.Nodes), parsed.Issues)
	}
	if parsed.Nodes[0].Name != "HK-01" || parsed.Nodes[0].Type != "ss" || parsed.Nodes[1].Name != "JP-01" {
		t.Errorf("round-trip nodes mismatch: %+v", parsed.Nodes)
	}
}

func TestRenderSubscriptionConfig_DeduplicatesProxyNames(t *testing.T) {
	input := runtimeconfig.SubscriptionRenderInput{
		Profile: clash.PortProfile{
			Name: "Dup-Pool",
			ProxySettings: clash.PortProfileProxySettings{
				StrategyType: clash.PortProfileStrategySelect,
			},
		},
		Nodes: []*clash.ProxyNode{
			newSubscriptionNode(t, 1, "Same-Name", "ss", "1.1.1.1", 8388),
			newSubscriptionNode(t, 2, "Same-Name", "ss", "2.2.2.2", 8388),
		},
	}
	res, err := runtimeconfig.RenderSubscriptionConfig(input)
	if err != nil {
		t.Fatalf("RenderSubscriptionConfig failed: %v", err)
	}
	doc := decodeSubscriptionYAML(t, res.Content)
	groups := doc["proxy-groups"].([]any)
	group := groups[0].(map[string]any)

	// select 策略：不渲染 url/interval/strategy，只保留 name/type/proxies。
	if group["type"] != clash.PortProfileStrategySelect {
		t.Errorf("expected select group type, got %v", group["type"])
	}
	if _, exists := group["url"]; exists {
		t.Errorf("select group must not render url")
	}
	members := group["proxies"].([]any)
	if len(members) != 2 || members[0] == members[1] {
		t.Errorf("duplicate proxy names were not de-duplicated: %#v", members)
	}
	if members[0] != "Same-Name" || members[1] != "Same-Name-2" {
		t.Errorf("unexpected de-duplicated names: %#v", members)
	}
}

func TestRenderSubscriptionConfig_RejectsEmptyNodes(t *testing.T) {
	_, err := runtimeconfig.RenderSubscriptionConfig(runtimeconfig.SubscriptionRenderInput{
		Profile: clash.PortProfile{Name: "Empty"},
	})
	if err == nil {
		t.Fatal("expected error when no nodes are bound")
	}
}

func TestRenderSubscriptionConfig_SanitizesFilenameAndUsesURLTestFields(t *testing.T) {
	input := runtimeconfig.SubscriptionRenderInput{
		Profile: clash.PortProfile{
			Name: "My Pool / A:B",
			ProxySettings: clash.PortProfileProxySettings{
				StrategyType:        clash.PortProfileStrategyURLTest,
				TestURL:             "https://example.com/204",
				TestIntervalSeconds: 120,
			},
		},
		Nodes: []*clash.ProxyNode{
			newSubscriptionNode(t, 1, "A", "ss", "1.1.1.1", 8388),
		},
	}
	res, err := runtimeconfig.RenderSubscriptionConfig(input)
	if err != nil {
		t.Fatalf("RenderSubscriptionConfig failed: %v", err)
	}
	for _, bad := range []string{"/", ":", " ", "\\"} {
		if strings.Contains(res.Filename, bad) {
			t.Errorf("filename %q must not contain %q", res.Filename, bad)
		}
		if strings.Contains(res.GroupName, bad) {
			t.Errorf("group name %q must not contain %q", res.GroupName, bad)
		}
	}
	if !strings.HasSuffix(res.Filename, ".yaml") {
		t.Errorf("expected .yaml suffix, got %q", res.Filename)
	}
	if res.StrategyType != clash.PortProfileStrategyURLTest {
		t.Errorf("expected url-test strategy, got %q", res.StrategyType)
	}

	doc := decodeSubscriptionYAML(t, res.Content)
	group := doc["proxy-groups"].([]any)[0].(map[string]any)
	if group["url"] != "https://example.com/204" {
		t.Errorf("expected custom test url, got %v", group["url"])
	}
	if group["interval"] != 120 {
		t.Errorf("expected interval 120, got %v", group["interval"])
	}
}
