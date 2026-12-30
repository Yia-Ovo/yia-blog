package convert

import (
	"blog-server/api/dto"
	appresult "blog-server/app/result"
)

// ArticleImageUploadResultToDTO 在API边界投影结果，保留nil和集合语义。
func ArticleImageUploadResultToDTO(value *appresult.ArticleImageUploadResult) *dto.ArticleImageUploadResp {
	if value == nil {
		return nil
	}
	return &dto.ArticleImageUploadResp{
		URL:         value.URL,
		Width:       value.Width,
		Height:      value.Height,
		ContentType: value.ContentType,
	}
}

// ArticleImageUploadResultListToDTO 在API边界投影结果，保留nil和集合语义。
func ArticleImageUploadResultListToDTO(values []appresult.ArticleImageUploadResult) []dto.ArticleImageUploadResp {
	if values == nil {
		return nil
	}
	output := make([]dto.ArticleImageUploadResp, len(values))
	for index := range values {
		output[index] = *ArticleImageUploadResultToDTO(&values[index])
	}
	return output
}
