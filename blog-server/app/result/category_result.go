package result

// PageResult 是独立用例结果；HTTP响应由API层投影。
type PageResult struct {
	Total    int64       `json:"total"`    // 总条数
	Pages    int         `json:"pages"`    // 总页数
	List     interface{} `json:"list"`     // 数据列表
	PageNum  int         `json:"pageNum"`  // 当前页码
	PageSize int         `json:"pageSize"` // 每页条数
}
