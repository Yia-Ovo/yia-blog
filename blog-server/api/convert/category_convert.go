package convert

import (
	"blog-server/api/dto"
	appcommand "blog-server/app/command"
	appresult "blog-server/app/result"
)

// PageResultToDTO 在API边界投影结果，保留nil和集合语义。
func PageResultToDTO(value *appresult.PageResult) *dto.PageResult {
	if value == nil {
		return nil
	}
	return &dto.PageResult{
		Total:    value.Total,
		Pages:    value.Pages,
		List:     NonAIResultToDTO(value.List),
		PageNum:  value.PageNum,
		PageSize: value.PageSize,
	}
}

// PageResultListToDTO 在API边界投影结果，保留nil和集合语义。
func PageResultListToDTO(values []appresult.PageResult) []dto.PageResult {
	if values == nil {
		return nil
	}
	output := make([]dto.PageResult, len(values))
	for index := range values {
		output[index] = *PageResultToDTO(&values[index])
	}
	return output
}

// CreateCategoryCommandFromDTO 从HTTP契约构造独立用例输入，保留缺失与显式零值。
func CreateCategoryCommandFromDTO(value *dto.CreateCategoryReq) *appcommand.CreateCategoryCommand {
	if value == nil {
		return nil
	}
	return &appcommand.CreateCategoryCommand{
		Name:   value.Name,
		Sort:   value.Sort,
		Status: value.Status,
	}
}

// CategoryPageCommandFromDTO 从HTTP契约构造独立用例输入，保留缺失与显式零值。
func CategoryPageCommandFromDTO(value *dto.CategoryPageQuery) *appcommand.CategoryPageCommand {
	if value == nil {
		return nil
	}
	return &appcommand.CategoryPageCommand{
		PageParamsCommand: *PageParamsCommandFromDTO(&value.PageParams),
		PageNum:           value.PageNum,
		PageSize:          value.PageSize,
		Name:              value.Name,
		Status:            value.Status,
	}
}

// PageParamsCommandFromDTO 从HTTP契约构造独立用例输入，保留缺失与显式零值。
func PageParamsCommandFromDTO(value *dto.PageParams) *appcommand.PageParamsCommand {
	if value == nil {
		return nil
	}
	return &appcommand.PageParamsCommand{
		PageNum:  value.PageNum,
		PageSize: value.PageSize,
	}
}
