package handler

import (
	"bytes"
	"encoding/json"
	"github.com/gin-gonic/gin"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestStudySaveRequiresExplicitExpectedRevision(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	h := NewAIHandler(nil)
	engine.POST("/study/save", h.SaveStudy)
	req := httptest.NewRequest(http.MethodPost, "/study/save", bytes.NewBufferString(`{"origin_link_id":"study_link_00000001","request_id":"study_save_request01","archive":"完整原档"}`))
	req.Header.Set("Content-Type", "application/json")
	resp := httptest.NewRecorder()
	engine.ServeHTTP(resp, req)
	var body struct {
		Code int `json:"code"`
		Data any `json:"data"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if resp.Code != http.StatusOK || body.Code == 200 || body.Data != nil {
		t.Fatalf("missing version was accepted: %d %s", resp.Code, resp.Body.String())
	}
}

func TestStudyDeviceTurnRequiresExplicitExpectedRevision(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.POST("/study/turn", NewAIHandler(nil).DeviceStudyTurn)
	req := httptest.NewRequest(http.MethodPost, "/study/turn", bytes.NewBufferString(`{"origin_link_id":"study_link_00000001","study_id":"gx-police-ai-exam","request_id":"study_turn_request01","conversation_id":"native-study-session01","question":"完整问题","answer":"已完成回答"}`))
	req.Header.Set("Content-Type", "application/json")
	resp := httptest.NewRecorder()
	engine.ServeHTTP(resp, req)
	var body struct {
		Code int `json:"code"`
		Data any `json:"data"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if resp.Code != http.StatusOK || body.Code == 200 || body.Data != nil {
		t.Fatalf("missing turn base revision accepted: %d %s", resp.Code, resp.Body.String())
	}
}
