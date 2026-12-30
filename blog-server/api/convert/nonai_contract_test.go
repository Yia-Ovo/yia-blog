package convert

import (
	"blog-server/api/dto"
	appresult "blog-server/app/result"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestUserInfoResultPreservesHTTPWhitelistAndOptionalTimestamp(t *testing.T) {
	at := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	value := &appresult.UserInfoResult{
		UserBaseResult: appresult.UserBaseResult{ID: 7, NickName: "reader", Status: 1, TokenVersion: 12},
		CreateAt:       at, UpdateAt: at,
	}
	body, err := json.Marshal(UserInfoResultToDTO(value))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"id":7,"nick_name":"reader","avatar":"","status":1,"gender":0,"signature":"","email":"","create_at":"2026-12-30T00:00:00Z","update_at":"2026-12-30T00:00:00Z"}`
	if string(body) != want {
		t.Fatalf("response contract changed: %s", body)
	}
	if UserInfoResultToDTO(nil) != nil {
		t.Fatal("nil result must remain nil")
	}
}

func TestPageProjectionPreservesEmptyListsAndProjectsNestedAuthors(t *testing.T) {
	page := &appresult.PageResult{List: []map[string]interface{}{
		{"author": &appresult.AuthorInfoResult{Type: "user", Name: "reader"}},
		{"author": (*appresult.AuthorInfoResult)(nil)},
	}}
	output := PageResultToDTO(page)
	items := output.List.([]map[string]interface{})
	if _, ok := items[0]["author"].(*dto.AuthorInfo); !ok {
		t.Fatal("nested author escaped the API DTO boundary")
	}
	if author, ok := items[1]["author"].(*dto.AuthorInfo); !ok || author != nil {
		t.Fatal("missing author must remain a typed nil DTO")
	}
	empty := &appresult.PageResult{List: []appresult.ManagedArticleResult{}}
	body, err := json.Marshal(PageResultToDTO(empty))
	if err != nil || !strings.Contains(string(body), `"list":[]`) {
		t.Fatalf("empty list changed to null: %s %v", body, err)
	}
	item := &appresult.ManagedArticleResult{ID: 3}
	body, err = json.Marshal(ManagedArticleResultToDTO(item))
	if err != nil || strings.Contains(string(body), `"content"`) {
		t.Fatalf("list item gained omitted content: %s %v", body, err)
	}
}

func TestCategoryCommandDistinguishesMissingAndExplicitZero(t *testing.T) {
	missing := CreateCategoryCommandFromDTO(&dto.CreateCategoryReq{Name: "category"})
	zero := 0
	explicit := CreateCategoryCommandFromDTO(&dto.CreateCategoryReq{Name: "category", Status: &zero})
	if missing.Status != nil || explicit.Status == nil || *explicit.Status != 0 {
		t.Fatal("command mapping collapsed missing and explicit zero")
	}
	if CreateCategoryCommandFromDTO(nil) != nil {
		t.Fatal("nil command input must remain nil")
	}
}

func TestWeatherUnavailableResultPreservesNullAndOmittedReason(t *testing.T) {
	value := &appresult.WeatherCurrentResult{Status: "unavailable"}
	body, err := json.Marshal(WeatherCurrentResultToDTO(value))
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != `{"status":"unavailable","location":null,"weather":null,"stale":false}` {
		t.Fatalf("weather response changed: %s", body)
	}
}
