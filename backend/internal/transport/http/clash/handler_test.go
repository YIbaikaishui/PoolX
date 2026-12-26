package clash_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	clashapp "github.com/Rain-kl/Foam/backend/internal/application/clash"
	"github.com/Rain-kl/Foam/backend/internal/infra/persistence/relational"
	clashhttp "github.com/Rain-kl/Foam/backend/internal/transport/http/clash"
	"github.com/gin-gonic/gin"
)

func setupTestServer(t *testing.T) (*gin.Engine, *clashapp.Service) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	ctx := context.Background()
	tmpDir := t.TempDir()
	db, err := relational.OpenSQLite(ctx, tmpDir+"/test.db")
	if err != nil {
		t.Fatalf("failed to create test db: %v", err)
	}
	// 必须先于 t.TempDir 的清理关闭连接：Cleanup 是后进先出，
	// 这样 Windows 上删除临时目录时 SQLite 文件句柄已经释放。
	t.Cleanup(func() { _ = db.Close() })

	if err := db.InitializeSchema(ctx); err != nil {
		t.Fatalf("failed to initialize schema: %v", err)
	}

	sourceRepo := relational.NewSourceConfigRepository(db)
	nodeRepo := relational.NewProxyNodeRepository(db)
	testResRepo := relational.NewNodeTestResultRepository(db)
	profileRepo := relational.NewPortProfileRepository(db)
	tplRepo := relational.NewPortProfileTemplateRepository(db)
	rtRepo := relational.NewRuntimeConfigRepository(db)
	kernelRepo := relational.NewKernelInstanceRepository(db)

	svc := clashapp.NewService(sourceRepo, nodeRepo, testResRepo, profileRepo, tplRepo, rtRepo, kernelRepo, nil)
	handler := clashhttp.NewHandler(svc)

	engine := gin.New()
	adminGroup := engine.Group("/api/v1/admin")
	handler.Register(adminGroup)

	return engine, svc
}

func TestUploadConfigAndListNodesHTTP(t *testing.T) {
	engine, _ := setupTestServer(t)

	uploadBody := map[string]string{
		"filename": "test.yaml",
		"raw_content": `
proxies:
  - name: "Node-HTTP-1"
    type: ss
    server: 8.8.8.8
    port: 8388
    cipher: aes-256-gcm
    password: "pass"
`,
	}
	bodyBytes, _ := json.Marshal(uploadBody)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/clash/source-configs/upload", bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	engine.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected HTTP 201 Created, got %d, body=%s", rec.Code, rec.Body.String())
	}

	var res struct {
		ErrorMsg string `json:"error_msg"`
		Data     struct {
			Config struct {
				ID int `json:"id"`
			} `json:"config"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("failed to parse json response: %v", err)
	}

	if res.Data.Config.ID <= 0 {
		t.Fatalf("expected positive config ID, got %d", res.Data.Config.ID)
	}

	// Confirm
	confirmReq := httptest.NewRequest(http.MethodPost, "/api/v1/admin/clash/source-configs/1/confirm", nil)
	confirmRec := httptest.NewRecorder()
	engine.ServeHTTP(confirmRec, confirmReq)

	if confirmRec.Code != http.StatusOK {
		t.Fatalf("expected HTTP 200, got %d", confirmRec.Code)
	}

	// List nodes
	listReq := httptest.NewRequest(http.MethodGet, "/api/v1/admin/clash/nodes", nil)
	listRec := httptest.NewRecorder()
	engine.ServeHTTP(listRec, listReq)

	if listRec.Code != http.StatusOK {
		t.Fatalf("expected HTTP 200, got %d", listRec.Code)
	}
}

func TestKernelStatusHTTP(t *testing.T) {
	engine, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/clash/runtime/status", nil)
	rec := httptest.NewRecorder()

	engine.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected HTTP 200, got %d, body=%s", rec.Code, rec.Body.String())
	}
}

func doJSONRequest(t *testing.T, engine http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var bodyBytes []byte
	if body != nil {
		var err error
		bodyBytes, err = json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal request body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(bodyBytes))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)
	return rec
}

const multiProtocolFixture = `
proxies:
  - name: "HK-Node-01"
    type: ss
    server: 10.0.0.1
    port: 8388
    cipher: aes-128-gcm
    password: "pass-1"
  - name: "HK-Node-02"
    type: ss
    server: 10.0.0.2
    port: 8389
    cipher: aes-128-gcm
    password: "pass-2"
  - name: "US-Node-01"
    type: vmess
    server: 10.0.0.3
    port: 443
    uuid: "a3b82384-143f-423c-a612-42171171a812"
`

func uploadAndConfirmFixture(t *testing.T, engine http.Handler) {
	t.Helper()
	rec := doJSONRequest(t, engine, http.MethodPost, "/api/v1/admin/clash/source-configs/upload", map[string]string{
		"filename":    "pool.yaml",
		"raw_content": multiProtocolFixture,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload expected 201, got %d body=%s", rec.Code, rec.Body.String())
	}
	confirm := doJSONRequest(t, engine, http.MethodPost, "/api/v1/admin/clash/source-configs/1/confirm", nil)
	if confirm.Code != http.StatusOK {
		t.Fatalf("confirm expected 200, got %d body=%s", confirm.Code, confirm.Body.String())
	}
}

func TestListNodesFilterSortAndProtocolsHTTP(t *testing.T) {
	engine, _ := setupTestServer(t)
	uploadAndConfirmFixture(t, engine)

	// 协议筛选：type=vmess 只返回 1 个节点
	vmessRec := doJSONRequest(t, engine, http.MethodGet, "/api/v1/admin/clash/nodes?type=vmess", nil)
	if vmessRec.Code != http.StatusOK {
		t.Fatalf("list nodes(type=vmess) expected 200, got %d body=%s", vmessRec.Code, vmessRec.Body.String())
	}
	var vmessRes struct {
		Data struct {
			Items []struct {
				Name string `json:"name"`
				Type string `json:"type"`
			} `json:"items"`
			Total int `json:"total"`
		} `json:"data"`
	}
	if err := json.Unmarshal(vmessRec.Body.Bytes(), &vmessRes); err != nil {
		t.Fatalf("decode vmess list: %v", err)
	}
	if vmessRes.Data.Total != 1 || len(vmessRes.Data.Items) != 1 || vmessRes.Data.Items[0].Name != "US-Node-01" || vmessRes.Data.Items[0].Type != "vmess" {
		t.Errorf("type=vmess filter mismatch: %+v", vmessRes.Data)
	}

	// 延迟排序参数被接受
	for _, sort := range []string{"latency_asc", "latency_desc", "unknown-sort"} {
		rec := doJSONRequest(t, engine, http.MethodGet, "/api/v1/admin/clash/nodes?sort="+sort, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("list nodes(sort=%s) expected 200, got %d body=%s", sort, rec.Code, rec.Body.String())
		}
		var res struct {
			Data struct {
				Total int `json:"total"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("decode list(sort=%s): %v", sort, err)
		}
		if res.Data.Total != 3 {
			t.Errorf("sort=%s should not drop nodes, got total=%d", sort, res.Data.Total)
		}
	}

	// 协议统计
	statsRec := doJSONRequest(t, engine, http.MethodGet, "/api/v1/admin/clash/nodes/protocols", nil)
	if statsRec.Code != http.StatusOK {
		t.Fatalf("protocol stats expected 200, got %d body=%s", statsRec.Code, statsRec.Body.String())
	}
	var statsRes struct {
		ErrorMessage string `json:"error_msg"`
		Data         struct {
			Items []struct {
				Type  string `json:"type"`
				Count int    `json:"count"`
			} `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(statsRec.Body.Bytes(), &statsRes); err != nil {
		t.Fatalf("decode protocol stats: %v", err)
	}
	if statsRes.ErrorMessage != "" {
		t.Errorf("unexpected error_msg %q", statsRes.ErrorMessage)
	}
	if len(statsRes.Data.Items) != 2 {
		t.Fatalf("expected 2 protocol stats, got %+v", statsRes.Data.Items)
	}
	if statsRes.Data.Items[0].Type != "ss" || statsRes.Data.Items[0].Count != 2 {
		t.Errorf("expected ss=2 first, got %+v", statsRes.Data.Items)
	}
	if statsRes.Data.Items[1].Type != "vmess" || statsRes.Data.Items[1].Count != 1 {
		t.Errorf("expected vmess=1 second, got %+v", statsRes.Data.Items)
	}
}

func TestExportPortProfileSubscriptionHTTP(t *testing.T) {
	engine, _ := setupTestServer(t)
	uploadAndConfirmFixture(t, engine)

	createRec := doJSONRequest(t, engine, http.MethodPost, "/api/v1/admin/clash/port-profiles", map[string]any{
		"name":        "HTTP-Pool",
		"listen_host": "127.0.0.1",
		"mixed_port":  7999,
		"kernel_type": "mihomo",
		"proxy_settings": map[string]any{
			"strategy_type": "rotation",
		},
		"node_ids": []int{1, 2, 3},
	})
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create profile expected 201, got %d body=%s", createRec.Code, createRec.Body.String())
	}
	var createRes struct {
		Data struct {
			Profile struct {
				ID int `json:"id"`
			} `json:"profile"`
		} `json:"data"`
	}
	if err := json.Unmarshal(createRec.Body.Bytes(), &createRes); err != nil {
		t.Fatalf("decode create profile: %v", err)
	}
	profileID := createRes.Data.Profile.ID
	if profileID <= 0 {
		t.Fatalf("expected positive profile id, got %d", profileID)
	}

	exportRec := doJSONRequest(t, engine, http.MethodGet, fmt.Sprintf("/api/v1/admin/clash/port-profiles/%d/export", profileID), nil)
	if exportRec.Code != http.StatusOK {
		t.Fatalf("export expected 200, got %d body=%s", exportRec.Code, exportRec.Body.String())
	}
	var exportRes struct {
		ErrorMessage string `json:"error_msg"`
		Data         struct {
			Filename     string `json:"filename"`
			GroupName    string `json:"group_name"`
			StrategyType string `json:"strategy_type"`
			ProxyCount   int    `json:"proxy_count"`
			Checksum     string `json:"checksum"`
			Content      string `json:"content"`
		} `json:"data"`
	}
	if err := json.Unmarshal(exportRec.Body.Bytes(), &exportRes); err != nil {
		t.Fatalf("decode export: %v", err)
	}
	if exportRes.ErrorMessage != "" {
		t.Errorf("unexpected error_msg %q", exportRes.ErrorMessage)
	}
	if exportRes.Data.ProxyCount != 3 {
		t.Errorf("expected proxy_count 3, got %d", exportRes.Data.ProxyCount)
	}
	if exportRes.Data.StrategyType != "load-balance" {
		t.Errorf("rotation export should report load-balance, got %q", exportRes.Data.StrategyType)
	}
	if exportRes.Data.Filename != "HTTP-Pool.yaml" || exportRes.Data.Checksum == "" {
		t.Errorf("unexpected filename/checksum: %q / %q", exportRes.Data.Filename, exportRes.Data.Checksum)
	}
	for _, want := range []string{"proxies:", "proxy-groups:", "MATCH,HTTP-Pool", "HK-Node-01", "US-Node-01"} {
		if !strings.Contains(exportRes.Data.Content, want) {
			t.Errorf("exported content missing %q", want)
		}
	}
	if strings.Contains(exportRes.Data.Content, "listeners:") {
		t.Errorf("subscription export must not contain listeners")
	}

	// 不存在的端口配置 → 404
	notFoundRec := doJSONRequest(t, engine, http.MethodGet, "/api/v1/admin/clash/port-profiles/999999/export", nil)
	if notFoundRec.Code != http.StatusNotFound {
		t.Errorf("export of missing profile expected 404, got %d body=%s", notFoundRec.Code, notFoundRec.Body.String())
	}
}
