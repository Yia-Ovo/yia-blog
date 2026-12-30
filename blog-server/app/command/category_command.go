package command

// CreateCategoryCommand 是独立用例输入；HTTP绑定由API层完成。
type CreateCategoryCommand struct {
	Name   string // 名称必填
	Sort   int    // 排序
	Status *int   // 未传默认启用，显式 0 创建禁用分类
}

// CategoryPageCommand 是独立用例输入；HTTP绑定由API层完成。
type CategoryPageCommand struct {
	PageParamsCommand        // 嵌套通用分页
	PageNum           int    // 页码，默认1
	PageSize          int    // 每页条数
	Name              string // 分类名称（模糊查询）
	Status            *int   // 状态（1正常/0禁用，指针支持不传）
}

// PageParamsCommand 是独立用例输入；HTTP绑定由API层完成。
type PageParamsCommand struct {
	PageNum  int // 页码，默认1
	PageSize int // 每页条数
}
