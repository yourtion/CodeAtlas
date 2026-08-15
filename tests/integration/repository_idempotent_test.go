package integration

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/yourtionguo/CodeAtlas/internal/api"
)

// TestCreateRepository_Idempotent 验证重名仓库创建的幂等语义：
// repositories.name 有唯一约束，二次上传（CLI upload 重复执行）此前会撞
// 约束报 500。现在同名应返回已有仓库（200），保证 upload 可重复执行。
func TestCreateRepository_Idempotent(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	testDB := SetupTestDB(t)
	defer testDB.TeardownTestDB(t)

	gin.SetMode(gin.TestMode)
	server := api.NewServer(testDB.DB, nil)
	router := server.SetupRouter()

	body := `{"name": "idempotent-test-repo", "url": "https://example.com/repo.git"}`

	post := func() (int, map[string]interface{}) {
		t.Helper()
		req, _ := http.NewRequest("POST", "/api/v1/repositories", bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		var resp map[string]interface{}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode response (status %d): %v — body: %s", w.Code, err, w.Body.String())
		}
		return w.Code, resp
	}

	code1, resp1 := post()
	if code1 != http.StatusCreated {
		t.Fatalf("first create: expected 201, got %d (%v)", code1, resp1)
	}
	repoID1, _ := resp1["repo_id"].(string)
	if repoID1 == "" {
		t.Fatalf("first create: missing repo_id in response: %v", resp1)
	}

	code2, resp2 := post()
	if code2 != http.StatusOK {
		t.Fatalf("duplicate create: expected 200 (existing repo), got %d (%v)", code2, resp2)
	}
	repoID2, _ := resp2["repo_id"].(string)
	if repoID2 != repoID1 {
		t.Errorf("duplicate create should return existing repo %s, got %s", repoID1, repoID2)
	}
}
