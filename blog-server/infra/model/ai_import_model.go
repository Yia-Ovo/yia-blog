package model

import "time"

// AIImportedThreadModel 从同步服务写入的受保护副本读取，账号归属由目录决定。
type AIImportedThreadModel struct {
	Version          int              `json:"version"`
	ID               string           `json:"id"`
	Title            string           `json:"title"`
	Workspace        string           `json:"workspace"`
	UpdatedAt        time.Time        `json:"updated_at"`
	Archived         *bool            `json:"archived,omitempty"`
	CatalogUpdatedAt time.Time        `json:"catalog_updated_at,omitempty"`
	Messages         []AIMessageModel `json:"messages"`
}

// AIImportCatalogModel 单独保留先于正文到达的目录状态，不占用会话正文配额。
type AIImportCatalogModel struct {
	Version int                                  `json:"version"`
	AdminID uint64                               `json:"admin_id"`
	Entries map[string]AIImportCatalogEntryModel `json:"entries"`
}

type AIImportCatalogEntryModel struct {
	Archived   *bool     `json:"archived"`
	ObservedAt time.Time `json:"observed_at"`
}
